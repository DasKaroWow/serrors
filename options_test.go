package serrors

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestWithLabel(t *testing.T) {
	d := New("app", WithLabel("service"))
	err := d.Wrap("op", errors.New("x"))
	assert.Equal(t, "service: op: x", err.Error())

	t.Run("EmptyLabel", func(t *testing.T) {
		t.Run("OmitsLabelAndDelimiter", func(t *testing.T) {
			d := New("")
			err := d.Wrap("op", errors.New("x"))
			assert.Equal(t, "op: x", err.Error())
		})

		t.Run("MultipleOps", func(t *testing.T) {
			outer := New("")
			inner := New("")
			err := outer.Wrap("outer", inner.Wrap("inner", errors.New("x")))
			assert.Equal(t, "inner: outer: x", err.Error())
		})

		t.Run("EmptyLabelViaSentinel", func(t *testing.T) {
			d := New("")
			s := d.Sentinel("op")
			assert.Equal(t, "op", s.Error())
		})

		t.Run("WithLabelOption", func(t *testing.T) {
			d := New("app").With(WithLabel(""))
			err := d.Wrap("op", errors.New("x"))
			assert.Equal(t, "op: x", err.Error())
		})
	})
}

func TestWithBase(t *testing.T) {
	t.Run("EstablishesIsALink", func(t *testing.T) {
		base := New("base")
		sub := New("sub", WithBase(base))
		err := sub.Wrap("op", errors.New("x"))
		assert.ErrorIs(t, err, sub.Root())
		assert.ErrorIs(t, err, base.Root(), "WithBase must establish is-a link")
	})

	t.Run("WorksWithWith", func(t *testing.T) {
		base := New("base")
		sub := base.With(WithLabel("sub"), WithBase(base))
		err := sub.Wrap("op", errors.New("x"))
		assert.ErrorIs(t, err, base.Root())
	})

	t.Run("TransitiveChain", func(t *testing.T) {
		root := New("root")
		mid := New("mid", WithBase(root))
		sub := New("sub", WithBase(mid))
		err := sub.Wrap("op", errors.New("x"))
		assert.ErrorIs(t, err, sub.Root())
		assert.ErrorIs(t, err, mid.Root())
		assert.ErrorIs(t, err, root.Root())
	})
}

func TestWithDelimiters(t *testing.T) {
	t.Run("CustomLabelDelimiter", func(t *testing.T) {
		d := New("app", WithDelimiters(Delimiters{
			Label: " | ",
			Part:  ": ",
			Join:  "; ",
		}))
		err := d.Wrap("op", errors.New("x"))
		assert.Equal(t, "app | op: x", err.Error())
	})

	t.Run("CustomPartDelimiter", func(t *testing.T) {
		d := New("app", WithDelimiters(Delimiters{
			Label: ": ",
			Part:  " > ",
			Join:  "; ",
		}))
		inner := d.Wrap("inner", errors.New("x"))
		outer := d.Wrap("outer", inner)
		// chain walk collects ["outer","inner"], reversed to ["inner","outer"]; tail="x"
		// assembly: "app" + ": " + strings.Join(["inner","outer","x"], " > ")
		assert.Equal(t, "app: inner > outer > x", outer.Error())
	})

	t.Run("CustomJoinDelimiter", func(t *testing.T) {
		d := New("app", WithDelimiters(Delimiters{
			Label: ": ",
			Part:  ": ",
			Join:  " & ",
		}))
		err := d.Wrap("batch", errors.New("first"), errors.New("second"))
		assert.Equal(t, "app: batch: first & second", err.Error())
	})

	t.Run("AllCustom", func(t *testing.T) {
		d := New("app", WithDelimiters(Delimiters{
			Label: " | ",
			Part:  " > ",
			Join:  " & ",
		}))
		err := d.Wrap("batch", errors.New("first"), errors.New("second"))
		assert.Equal(t, "app | batch > first & second", err.Error())
	})

	t.Run("SingleOverridesField", func(t *testing.T) {
		// WithLabelDelimiter only changes Label; Part and Join remain at their previous values.
		d := New("app",
			WithDelimiters(Delimiters{
				Label: " | ",
				Part:  " > ",
				Join:  " & ",
			}),
			WithLabelDelimiter(": "),
		)
		err := d.Wrap("batch", errors.New("first"), errors.New("second"))
		assert.Equal(t, "app: batch > first & second", err.Error())
	})

	t.Run("NestedPrefixStripping", func(t *testing.T) {
		// Label=" | " is used both in the outer assembly and as the prefix stripped from
		// nested *Error strings inside format(), preventing "app | app | a: x" redundancy.
		d := New("app", WithDelimiters(Delimiters{
			Label: " | ",
			Part:  ": ",
			Join:  "; ",
		}))
		err1 := d.Wrap("a", errors.New("x"))
		err2 := d.Wrap("b", errors.New("y"))
		batch := d.Wrap("batch", err1, err2)
		assert.Equal(t, "app | batch: a: x; b: y", batch.Error())
	})
}

func TestWithLabelDelimiter(t *testing.T) {
	d := New("app", WithLabelDelimiter(" | "))
	err := d.Wrap("op", errors.New("x"))
	assert.Equal(t, "app | op: x", err.Error())
}

func TestWithPartDelimiter(t *testing.T) {
	d := New("app", WithPartDelimiter(" > "))
	inner := d.Wrap("inner", errors.New("x"))
	outer := d.Wrap("outer", inner)
	assert.Equal(t, "app: inner > outer > x", outer.Error())
}

func TestWithJoinDelimiter(t *testing.T) {
	d := New("app", WithJoinDelimiter(" & "))
	err := d.Wrap("batch", errors.New("first"), errors.New("second"))
	assert.Equal(t, "app: batch: first & second", err.Error())
}

func TestWithFormatFunc(t *testing.T) {
	t.Run("SingleFormatter", func(t *testing.T) {
		d := New("app", WithFormatFunc(func(err error) (string, bool) {
			if err.Error() == "special" {
				return "formatted", true
			}
			return "", false
		}))
		err := d.Wrap("op", errors.New("special"))
		assert.Equal(t, "app: op: formatted", err.Error())
	})

	t.Run("LastMatchWins", func(t *testing.T) {
		var called []string
		d := New("app",
			WithFormatFunc(func(err error) (string, bool) {
				called = append(called, "first")
				return "first", true
			}),
			WithFormatFunc(func(err error) (string, bool) {
				called = append(called, "second")
				return "second", true
			}),
		)
		err := d.Wrap("op", errors.New("x"))
		_ = err.Error()
		assert.Equal(t, []string{"second"}, called, "last formatter wins; first must not be called")
	})
}

func TestWithFormatter(t *testing.T) {
	t.Run("OverridesDefaultAssembly", func(t *testing.T) {
		d := New("app", WithFormatter(FormatterFunc(func(err error, spec FormatSpec) string {
			return fmt.Sprintf("[%s] %s | %s", spec.Label, strings.Join(spec.Ops, "/"), spec.Apply(err))
		})))
		err := d.Wrap("op", errors.New("x"))
		assert.Equal(t, "[app] op | x", err.Error())
	})

	t.Run("EmptyTailForSentinel", func(t *testing.T) {
		d := New("app", WithFormatter(FormatterFunc(func(err error, spec FormatSpec) string {
			tail := ""
			if err != nil {
				tail = spec.Apply(err)
			}
			return fmt.Sprintf("[%s] ops=%d tail=%q", spec.Label, len(spec.Ops), tail)
		})))
		s := d.Sentinel("service")
		assert.Equal(t, "[app] ops=1 tail=\"\"", s.Error())
	})

	t.Run("OpsOrderAncestorFirst", func(t *testing.T) {
		d := New("app", WithFormatter(FormatterFunc(func(err error, spec FormatSpec) string {
			return strings.Join(spec.Ops, ", ")
		})))
		inner := d.Sentinel("inner")
		outer := inner.Derive("outer")
		// ops are prepended during the walk, producing ancestor-first order:
		// ["inner", "outer"]
		assert.Equal(t, "inner, outer", outer.Error())
	})

	t.Run("TailPreservesDelimiters", func(t *testing.T) {
		// Delimiters.Join controls the Delimiter inside Error() even when a Formatter is set.
		d := New("app",
			WithDelimiters(Delimiters{Label: ": ", Part: ": ", Join: " & "}),
			WithFormatter(FormatterFunc(func(err error, spec FormatSpec) string {
				return fmt.Sprintf("[%s] %s: %s", spec.Label, strings.Join(spec.Ops, "+"), spec.Apply(err))
			})),
		)
		err := d.Wrap("batch", errors.New("first"), errors.New("second"))
		// Error() = "first & second" (assembled with Join=" & ")
		assert.Equal(t, "[app] batch: first & second", err.Error())
	})
}
