package serrors

import (
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// testLogGroupValue implements slog.LogValuer for testing LogAttrs.
type testLogGroupValue struct {
	Host    string
	Attempt int
}

func (lv testLogGroupValue) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("host", lv.Host),
		slog.Int("attempt", lv.Attempt),
	)
}

// testLogStringValue implements slog.LogValuer but resolves to a non-group value.
type testLogStringValue struct{ v string }

func (lv testLogStringValue) LogValue() slog.Value {
	return slog.StringValue(lv.v)
}

func TestLogAttrs(t *testing.T) {
	// this test exists to make sure the constant is not changed accidentally
	t.Run("ConstantValue", func(t *testing.T) {
		assert.Equal(t, "data", DataKey)
	})

	t.Run("NoErrorNoAttrs", func(t *testing.T) {
		assert.Nil(t, LogAttrs(errors.New("plain"))) // no *Error nodes in chain
	})

	t.Run("NilDataNodeSkipped", func(t *testing.T) {
		err := Wrap("op", errors.New("x")) // *Error with nil Data
		assert.Nil(t, LogAttrs(err))
	})

	t.Run("SliceAttrPassedThrough", func(t *testing.T) {
		attrs := []slog.Attr{slog.String("host", "localhost"), slog.Int("port", 5432)}
		err := WrapWith("dial", attrs, errors.New("refused"))

		got := LogAttrs(err)
		assert.Equal(t, attrs, got)
	})

	t.Run("LogValuerGroupExpanded", func(t *testing.T) {
		stub := testLogGroupValue{Host: "localhost", Attempt: 3}
		err := WrapWith("dial", stub, errors.New("timeout"))

		attrs := LogAttrs(err)
		assert.Len(t, attrs, 2)
		assert.Equal(t, "host", attrs[0].Key)
		assert.Equal(t, "localhost", attrs[0].Value.String())
		assert.Equal(t, "attempt", attrs[1].Key)
		assert.Equal(t, int64(3), attrs[1].Value.Int64())
	})

	t.Run("LogValuerNonGroupWrappedAsData", func(t *testing.T) {
		stub := testLogStringValue{v: "v1"}
		err := WrapWith("op", stub, errors.New("x"))

		attrs := LogAttrs(err)
		assert.Len(t, attrs, 1)
		assert.Equal(t, "data", attrs[0].Key)
	})

	t.Run("ArbitraryTypeWrappedAsData", func(t *testing.T) {
		type SomeCtx struct{ Value string }
		err := WrapWith("dial", SomeCtx{"value"}, errors.New("x"))

		attrs := LogAttrs(err)
		assert.Len(t, attrs, 1)
		assert.Equal(t, "data", attrs[0].Key)
		_, ok := attrs[0].Value.Any().(SomeCtx)
		assert.True(t, ok)
	})

	t.Run("WalksChainCollectingAllNodes", func(t *testing.T) {
		type SomeCtx struct{ Value int }
		base := errors.New("root cause")
		inner := WrapWith("inner", SomeCtx{1}, base)
		outer := WrapWith("outer", SomeCtx{2}, inner)

		attrs := LogAttrs(outer)
		// both nodes are arbitrary types -> each becomes slog.Any("data", ...)
		assert.Len(t, attrs, 2)
		outerData, ok := attrs[0].Value.Any().(SomeCtx)
		assert.True(t, ok)
		assert.Equal(t, 2, outerData.Value)
		innerData, ok := attrs[1].Value.Any().(SomeCtx)
		assert.True(t, ok)
		assert.Equal(t, 1, innerData.Value)
	})

	t.Run("MixedChainNilDataNodesSkipped", func(t *testing.T) {
		stub := testLogGroupValue{Host: "localhost", Attempt: 1}
		base := errors.New("cause")
		middle := Wrap("middle", base)           // nil Data
		outer := WrapWith("outer", stub, middle) // has Data

		attrs := LogAttrs(outer)
		// outer's stub (LogValuer group) expands to 2 attrs; middle contributes nothing
		assert.Len(t, attrs, 2)
		assert.Equal(t, "host", attrs[0].Key)
		assert.Equal(t, "attempt", attrs[1].Key)
	})
}

func TestErrorLogValue(t *testing.T) {
	// this test exists to make sure the constant is not changed accidentally
	t.Run("ConstantValue", func(t *testing.T) {
		assert.Equal(t, "message", MessageKey)
	})

	t.Run("NoDataPlainString", func(t *testing.T) {
		err := Wrap("op", errors.New("something failed"))
		typedErr := err.(*Error)
		v := typedErr.LogValue()
		assert.Equal(t, slog.KindString, v.Kind())
		assert.Equal(t, typedErr.Error(), v.String())
	})

	t.Run("WithDataProducesGroup", func(t *testing.T) {
		type ConnCtx struct{ Host string }
		err := WrapWith("dial", ConnCtx{"localhost"}, errors.New("refused"))
		typedErr := err.(*Error)
		v := typedErr.LogValue()
		assert.Equal(t, slog.KindGroup, v.Kind())
		attrs := v.Group()
		assert.Equal(t, MessageKey, attrs[0].Key)
		assert.Equal(t, typedErr.Error(), attrs[0].Value.String())
	})

	t.Run("GroupContainsDataAttrs", func(t *testing.T) {
		stub := testLogGroupValue{Host: "localhost", Attempt: 3}
		err := WrapWith("op", stub, errors.New("x"))
		typedErr := err.(*Error)
		v := typedErr.LogValue()
		attrs := v.Group()
		// attrs[0] = MessageKey, attrs[1] = host, attrs[2] = attempt
		assert.Len(t, attrs, 3)
		assert.Equal(t, MessageKey, attrs[0].Key)
		assert.Equal(t, "host", attrs[1].Key)
		assert.Equal(t, "attempt", attrs[2].Key)
	})
}

func TestStackTraceLogValue(t *testing.T) {
	// this test exists to make sure the constant is not changed accidentally
	t.Run("ConstantValue", func(t *testing.T) {
		assert.Equal(t, "stack", StackTraceKey)
	})

	t.Run("EmptyStackTraceProducesEmptyGroup", func(t *testing.T) {
		var st StackTrace
		v := st.LogValue()
		assert.Equal(t, slog.KindGroup, v.Kind())
		assert.Empty(t, v.Group())
	})

	t.Run("NonEmptyStackTraceProducesGroup", func(t *testing.T) {
		st := CaptureStackTrace()
		v := st.LogValue()
		assert.Equal(t, slog.KindGroup, v.Kind())
		assert.NotEmpty(t, v.Group())
	})

	t.Run("ProducesOneAttrKeyedByStackTraceKey", func(t *testing.T) {
		st := CaptureStackTraceN(3, 0)
		attrs := st.LogValue().Group()
		// Option C: single attr keyed StackTraceKey containing all frames joined by "; "
		assert.Len(t, attrs, 1)
		assert.Equal(t, StackTraceKey, attrs[0].Key)
	})

	t.Run("AttrValueIsSemicolonJoinedString", func(t *testing.T) {
		st := CaptureStackTraceN(2, 0)
		attrs := st.LogValue().Group()
		assert.Len(t, attrs, 1)
		assert.Equal(t, slog.KindString, attrs[0].Value.Kind())
		assert.NotEmpty(t, attrs[0].Value.String())
	})

	t.Run("FramesFormattedAsFileLineFunction", func(t *testing.T) {
		st := CaptureStackTrace()
		v := st.LogValue()
		stackStr := v.Group()[0].Value.String()
		// each entry in the semicolon-separated string must contain a colon (file:line)
		for entry := range strings.SplitSeq(stackStr, "; ") {
			assert.Contains(t, entry, ":")
		}
	})

	t.Run("MultipleFramesJoinedBySemicolon", func(t *testing.T) {
		// capture at least 2 frames so the join separator is exercised
		st := CaptureStackTrace()
		attrs := st.LogValue().Group()
		assert.Len(t, attrs, 1)
		if len(st.Frames()) > 1 {
			assert.Contains(t, attrs[0].Value.String(), "; ")
		}
	})

	t.Run("ExpandedByLogAttrsWhenStoredAsData", func(t *testing.T) {
		d := New("service")
		st := CaptureStackTraceN(2, 0)
		err := d.WrapWith("op", st, errors.New("x"))

		attrs := LogAttrs(err)
		// StackTrace resolves to a group with one attr; attrsFromData inlines it
		assert.Len(t, attrs, 1)
		assert.Equal(t, StackTraceKey, attrs[0].Key)
		assert.Equal(t, slog.KindString, attrs[0].Value.Kind())
	})

	t.Run("ExpandedByLogValueWhenStoredAsData", func(t *testing.T) {
		d := New("service")
		st := CaptureStackTraceN(2, 0)
		err := d.WrapWith("op", st, errors.New("x"))
		typedErr := err.(*Error)

		v := typedErr.LogValue()
		// has Data -> group: [MessageKey, StackTraceKey]
		assert.Equal(t, slog.KindGroup, v.Kind())
		group := v.Group()
		assert.Equal(t, MessageKey, group[0].Key)
		assert.Equal(t, StackTraceKey, group[1].Key)
	})
}
