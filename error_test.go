package serrors

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

// testCustomError is a simple custom error type.
// Used for testing formatters.
type testCustomError struct {
	Code    int
	Message string
}

func (e *testCustomError) Error() string {
	return fmt.Sprintf("custom[%d]: %s", e.Code, e.Message)
}

// testMultiUnwrapError implements interface{ Unwrap() []error } and intentionally
// includes nil elements in its slice.
// Used for testing the nil unwrapping error guard in error formatting logic.
type testMultiUnwrapError struct {
	children []error
}

func (e *testMultiUnwrapError) Error() string {
	return fmt.Sprintf("many: %d children", len(e.children))
}

func (e *testMultiUnwrapError) Unwrap() []error {
	// Unwrap() []error is intentionally implemented here
	return e.children
}

func TestErrorDerive(t *testing.T) {
	t.Run("ProducesTypedSentinel", func(t *testing.T) {
		d := New("service")
		base := d.Sentinel("base")
		child := base.Derive("closed")

		assert.Equal(t, "closed", child.Op)
		assert.Equal(t, base, child.Err)
		assert.Same(t, d, child.Domain)
		assert.Equal(t, "service: base: closed", child.Error())
	})

	t.Run("ErrorsIsHierarchy", func(t *testing.T) {
		d := New("service")
		base := d.Sentinel("base")
		child := base.Derive("closed")

		assert.ErrorIs(t, child, base)
		assert.ErrorIs(t, child, d.Root())
	})

	t.Run("ErrorsAsInspectsOp", func(t *testing.T) {
		d := New("service")
		base := d.Sentinel("base")
		child := base.Derive("closed")

		var opErr *Error
		assert.True(t, errors.As(child, &opErr))
		assert.Equal(t, "closed", opErr.Op)
	})

	t.Run("InheritsParentDomain", func(t *testing.T) {
		parent := Default().Sentinel("parent")
		child := parent.Derive("detail")
		assert.Same(t, parent.Domain, child.Domain)
		assert.ErrorIs(t, child, Default().Root())
	})

	t.Run("MultiLevel", func(t *testing.T) {
		d := New("module")
		root := d.Root()
		a := d.Sentinel("a")
		ab := a.Derive("b")
		abc := ab.Derive("c")

		assert.Equal(t, "module: a: b: c", abc.Error())
		assert.ErrorIs(t, abc, ab)
		assert.ErrorIs(t, abc, a)
		assert.ErrorIs(t, abc, root)
	})
}

func TestErrorDetail(t *testing.T) {
	t.Run("ProducesWrappedLeaf", func(t *testing.T) {
		d := New("service")
		base := d.Sentinel("base")
		leaf := base.Detail("closed")

		assert.Equal(t, "service: base: closed", leaf.Error())
		assert.ErrorIs(t, leaf, base)
		assert.ErrorIs(t, leaf, d.Root())
		_, ok := leaf.(*Error)
		assert.False(t, ok, "Detail should return a plain error, not *Error")
	})

	t.Run("ChainsSentinel", func(t *testing.T) {
		parent := Default().Sentinel("parent")
		leaf := parent.Detail("detail")
		assert.ErrorIs(t, leaf, parent)
		assert.ErrorIs(t, leaf, Default().Root())
	})

	t.Run("RespectsCustomPartDelimiter", func(t *testing.T) {
		d := New("service", WithPartDelimiter(" > "))
		base := d.Sentinel("base")
		leaf := base.Detail("closed")
		assert.Equal(t, "service: base > closed", leaf.Error())
	})

	t.Run("NilDomainUsesDefaultPartDelimiter", func(t *testing.T) {
		// An *Error with nil Domain (e.g. a manually constructed sentinel) should
		// fall back to the default part delimiter rather than panic.
		base := &Error{Err: errors.New("base")}
		leaf := base.Detail("closed")
		assert.ErrorIs(t, leaf, base)
		assert.Contains(t, leaf.Error(), defaultPartDelimiter+"closed")
	})
}

func TestErrorDetailf(t *testing.T) {
	t.Run("FormatsMessage", func(t *testing.T) {
		d := New("service")
		base := d.Sentinel("base")
		leaf := base.Detailf("host %q unreachable after %d retries", "localhost", 3)

		assert.Equal(t, `service: base: host "localhost" unreachable after 3 retries`, leaf.Error())
		assert.ErrorIs(t, leaf, base)
	})

	t.Run("IsNotError", func(t *testing.T) {
		d := New("service")
		base := d.Sentinel("base")
		leaf := base.Detailf("code=%d", 99)

		_, ok := leaf.(*Error)
		assert.False(t, ok, "Detailf should return a plain error, not *Error")
	})

	t.Run("ChainsSentinel", func(t *testing.T) {
		parent := Default().Sentinel("parent")
		leaf := parent.Detailf("attempt %d failed", 1)
		assert.ErrorIs(t, leaf, parent)
		assert.ErrorIs(t, leaf, Default().Root())
	})

	t.Run("WrapsInnerErrorWithVerb", func(t *testing.T) {
		d := New("service")
		base := d.Sentinel("base")
		inner := errors.New("disk full")
		leaf := base.Detailf("write failed: %w", inner)

		assert.ErrorIs(t, leaf, base)
		assert.ErrorIs(t, leaf, inner)
		assert.Equal(t, "service: base: write failed: disk full", leaf.Error())
	})

	t.Run("RespectsCustomPartDelimiter", func(t *testing.T) {
		d := New("service", WithPartDelimiter(" > "))
		base := d.Sentinel("base")
		leaf := base.Detailf("attempt %d", 3)
		assert.Equal(t, "service: base > attempt 3", leaf.Error())
	})

	t.Run("NilDomainUsesDefaultPartDelimiter", func(t *testing.T) {
		// An *Error with nil Domain (e.g. a manually constructed sentinel) should
		// fall back to the default part delimiter rather than panic.
		base := &Error{Err: errors.New("base")}
		leaf := base.Detailf("attempt %d", 7)
		assert.ErrorIs(t, leaf, base)
		assert.Contains(t, leaf.Error(), defaultPartDelimiter+"attempt 7")
	})
}

func TestErrorError(t *testing.T) {
	t.Run("CustomTypeWithNoFormatterFallsBackToErrorMethod", func(t *testing.T) {
		d := New("service")
		wrappedErr := d.Wrap("some op", &testCustomError{
			Code:    123,
			Message: "something went wrong",
		})

		errStr := wrappedErr.Error()
		assert.Contains(t, errStr, "service: some op")
		assert.Contains(t, errStr, "custom[123]")
		assert.Contains(t, errStr, "something went wrong")
	})

	t.Run("WithGenericError", func(t *testing.T) {
		d := New("service")
		wrappedErr := d.Wrap("connect", errors.New("connection timeout"))
		assert.Equal(t, "service: connect: connection timeout", wrappedErr.Error())
	})

	t.Run("WithJoinedErrors", func(t *testing.T) {
		d := New("service")
		wrappedErr := d.Wrap("multiple operations", errors.New("first error"), errors.New("second error"))

		errStr := wrappedErr.Error()
		assert.Contains(t, errStr, "service: multiple operations")
		assert.Contains(t, errStr, "first error; second error")
	})

	t.Run("WithJoinedErrorsContainingNilChild", func(t *testing.T) {
		// errors.Join filters nils, so the nil guard inside the recursive format()
		// helper is only reachable via a custom type whose Unwrap() []error
		// returns a slice containing a nil element.
		d := New("service")
		wrappedErr := d.Wrap("nil child test", &testMultiUnwrapError{children: []error{errors.New("real"), nil}})

		errStr := wrappedErr.Error()
		assert.Contains(t, errStr, "service: nil child test")
		assert.Contains(t, errStr, "real")
		assert.Contains(t, errStr, "<nil>")
	})

	t.Run("WithNilError", func(t *testing.T) {
		// d.Wrap with all-nil returns nil, so exercise the nil-Err path via a literal
		d := New("service")
		wrappedErr := &Error{Op: "test operation", Err: nil, Domain: d}
		assert.Equal(t, "service: test operation", wrappedErr.Error())
	})

	t.Run("WithNestedEmptyError", func(t *testing.T) {
		// &Error{} with no Op and nil Err is a bare domain root; it contributes
		// no ops and no tail, so it is silently omitted from the output
		d := New("service")
		outer := &Error{Op: "outer", Err: &Error{}, Domain: d}
		assert.Equal(t, "service: outer", outer.Error())
	})

	t.Run("WithTwoLevelChain", func(t *testing.T) {
		d := New("service")
		// parent is the deeper ancestor (op="parent"), child is the outermost wrapper (op="child").
		// ops are prepended during the walk, producing ancestor-first order: ["parent", "child"].
		parent := &Error{Op: "parent", Domain: d}
		child := &Error{Op: "child", Err: parent, Domain: d}
		assert.Equal(t, "service: parent: child", child.Error())
	})

	t.Run("WithMultiLevelChain", func(t *testing.T) {
		d := New("service")
		// first is the deepest ancestor; child is the outermost wrapper
		// prepending during the walk produces ancestor-first order: ["first", "second", "third"]
		first := &Error{Op: "first", Domain: d}
		second := &Error{Op: "second", Err: first, Domain: d}
		third := &Error{Op: "third", Err: second, Domain: d}
		assert.Equal(t, "service: first: second: third", third.Error())
	})

	t.Run("WithNestedErrorFromDifferentDomain", func(t *testing.T) {
		// when format() encounters an *Error whose domain label differs from lbl,
		// HasPrefix returns false and the full string is returned as-is
		d := New("service")
		other := New("other")
		inner := other.Wrap("inner-op", errors.New("x")) // "other: inner-op: x"
		// pass two non-nil errors so Wrap uses errors.Join, making format() walk
		// the joined children and call format() on the *Error from "other"
		outer := d.Wrap("outer-op", inner, errors.New("y"))
		assert.Contains(t, outer.Error(), "other: inner-op: x")
	})

	t.Run("NilDomainFallsBackToDefault", func(t *testing.T) {
		// *Error with nil Domain uses Default(), nil-means-default convention
		err := &Error{Op: "op", Err: errors.New("bare")}
		assert.Equal(t, Default().Label()+": op: bare", err.Error())
	})
}

func TestErrorUnwrap(t *testing.T) {
	t.Run("ReturnsUnderlyingError", func(t *testing.T) {
		genericErr := errors.New("original error")
		wrappedErr := &Error{
			Op:  "test operation",
			Err: genericErr,
		}

		unwrapped := wrappedErr.Unwrap()
		assert.Equal(t, genericErr, unwrapped)
	})

	t.Run("WithNilError", func(t *testing.T) {
		wrappedErr := &Error{
			Op:  "test operation",
			Err: nil,
		}

		unwrapped := wrappedErr.Unwrap()
		assert.Nil(t, unwrapped)
	})
}

func TestErrorIs(t *testing.T) {
	t.Run("MatchesRoot", func(t *testing.T) {
		root := Default().Root()
		assert.Implements(t, (*error)(nil), root)

		genericErr := errors.New("some error")
		wrappedErr := &Error{
			Op:  "test",
			Err: genericErr,
		}

		// nil Domain falls back to Default(); error matches Default().Root()
		assert.True(t, errors.Is(wrappedErr, root))
	})

	t.Run("WithNilReceiverAndNilTarget", func(t *testing.T) {
		assert.False(t, (*Error)(nil).Is(nil))
		assert.False(t, (&Error{}).Is(nil))
	})

	t.Run("DelegatesToUnderlyingError", func(t *testing.T) {
		innerErr := errors.New("inner sentinel")
		wrappedErr := &Error{
			Op:  "test",
			Err: innerErr,
		}

		assert.True(t, errors.Is(wrappedErr, innerErr), "should match underlying error")
		assert.True(t, errors.Is(wrappedErr, Default().Root()), "should match root sentinel")
	})
}
