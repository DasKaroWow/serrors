package serrors

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNoopFormatFunc(t *testing.T) {
	result, ok := noopFormatFunc(errors.New("test error"))

	assert.False(t, ok)
	assert.Equal(t, "", result)
}

func TestFormatSpecApply(t *testing.T) {
	delims := defaultDelimiters()

	t.Run("NilErr", func(t *testing.T) {
		// Apply(nil) delegates to format(nil,...) which returns "<nil>" as a safeguard;
		// callers like defaultFormatter.Format guard with err != nil before calling Apply
		spec := FormatSpec{
			Label:      "app",
			Delimiters: delims,
		}
		assert.Equal(t, "<nil>", spec.Apply(nil))
	})

	t.Run("NoFormatters", func(t *testing.T) {
		// nil Formatters slice falls back to err.Error()
		spec := FormatSpec{
			Label:      "app",
			Delimiters: delims,
		}
		err := errors.New("fallback")
		assert.Equal(t, "fallback", spec.Apply(err))
	})

	t.Run("JoinedErrors", func(t *testing.T) {
		// Apply uses delims.Join to join children of errors.Join aggregates
		delims := Delimiters{Label: ": ", Part: ": ", Join: " & "}
		spec := FormatSpec{
			Label:      "app",
			Delimiters: delims,
		}
		errs := errors.Join(errors.New("first"), errors.New("second"))
		assert.Equal(t, "first & second", spec.Apply(errs))
	})

	t.Run("AppliesFormatters", func(t *testing.T) {
		var fn FormatFunc = func(err error) (string, bool) {
			if err.Error() == "raw" {
				return "formatted", true
			}
			return "", false
		}
		spec := FormatSpec{
			Label:      "app",
			formatters: []FormatFunc{fn},
			Delimiters: delims,
		}
		err := errors.New("raw")
		assert.Equal(t, "formatted", spec.Apply(err))
	})
}

func TestFormatterFunc(t *testing.T) {
	delims := defaultDelimiters()
	called := false
	fn := FormatterFunc(func(err error, spec FormatSpec) string {
		called = true
		return "custom: " + spec.Label
	})
	result := fn.Format(nil, FormatSpec{Label: "app", Delimiters: delims})
	assert.True(t, called)
	assert.Equal(t, "custom: app", result)
}

func TestDefaultFormatterFormat(t *testing.T) {
	delims := defaultDelimiters()
	formatter := DefaultFormatter()

	t.Run("LabelOnly", func(t *testing.T) {
		// no ops, no err -> just the label
		spec := FormatSpec{
			Label:      "app",
			Delimiters: delims,
		}
		assert.Equal(t, "app", formatter.Format(nil, spec))
	})

	t.Run("LabelAndOps", func(t *testing.T) {
		spec := FormatSpec{
			Label:      "app",
			Ops:        []string{"read", "open"},
			Delimiters: delims,
		}
		assert.Equal(t, "app: read: open", formatter.Format(nil, spec))
	})

	t.Run("LabelOpsAndTail", func(t *testing.T) {
		spec := FormatSpec{
			Label:      "app",
			Ops:        []string{"op"},
			Delimiters: delims,
		}
		err := errors.New("something went wrong")
		assert.Equal(t, "app: op: something went wrong", formatter.Format(err, spec))
	})

	t.Run("TailOnlyNoOps", func(t *testing.T) {
		spec := FormatSpec{
			Label:      "app",
			Delimiters: delims,
		}
		err := errors.New("something went wrong")
		assert.Equal(t, "app: something went wrong", formatter.Format(err, spec))
	})

	t.Run("CustomDelimiters", func(t *testing.T) {
		delims := Delimiters{
			Label: " | ",
			Part:  " > ",
			Join:  " & ",
		}
		spec := FormatSpec{
			Label:      "app",
			Ops:        []string{"read", "open"},
			Delimiters: delims,
		}
		err := errors.New("xxx")
		assert.Equal(t, "app | read > open > xxx", formatter.Format(err, spec))
	})
}

func TestFormat(t *testing.T) {
	delims := defaultDelimiters()

	t.Run("NilReturnsPlaceholder", func(t *testing.T) {
		// nil guard: safeguard for custom Unwrap() []error that returns nil elements
		result := format(nil, "app", delims, nil)
		assert.Equal(t, "<nil>", result)
	})

	t.Run("NestedError", func(t *testing.T) {
		t.Run("StripsMatchingLabelPrefix", func(t *testing.T) {
			// "app: op: x" starts with "app: " -> prefix stripped to "op: x"
			inner := &Error{
				Op:  "op",
				Err: errors.New("x"),
				Domain: &Domain{
					label:      "app",
					delimiters: delims,
				},
			}
			result := format(inner, "app", delims, nil)
			assert.Equal(t, "op: x", result)
		})

		t.Run("ReturnsFullStringWhenPrefixDiffers", func(t *testing.T) {
			// nested *Error from a different domain: HasPrefix("other: op: x", "app: ") == false
			inner := &Error{
				Op:  "op",
				Err: errors.New("x"),
				Domain: &Domain{
					label:      "other",
					delimiters: delims,
				},
			}
			result := format(inner, "app", delims, nil)
			assert.Equal(t, "other: op: x", result)
		})

		t.Run("CustomLabelDelimiterAffectsStripping", func(t *testing.T) {
			// stripping uses lbl + delims.Label, so a custom Label delimiter is respected
			custom := Delimiters{
				Label: " | ",
				Part:  ": ",
				Join:  "; ",
			}
			inner := &Error{
				Op:  "op",
				Err: errors.New("x"),
				Domain: &Domain{
					label:      "app",
					delimiters: custom,
				},
			}
			result := format(inner, "app", custom, nil)
			assert.Equal(t, "op: x", result)
		})
	})

	t.Run("JoinedErrors", func(t *testing.T) {
		t.Run("UsesDefaultJoinDelimiter", func(t *testing.T) {
			joined := errors.Join(errors.New("a"), errors.New("b"))
			result := format(joined, "app", delims, nil)
			assert.Equal(t, "a; b", result)
		})

		t.Run("UsesCustomJoinDelimiter", func(t *testing.T) {
			custom := Delimiters{
				Label: ": ",
				Part:  ": ",
				Join:  " & ",
			}
			joined := errors.Join(errors.New("a"), errors.New("b"))
			result := format(joined, "app", custom, nil)
			assert.Equal(t, "a & b", result)
		})

		t.Run("NilChildReturnsPlaceholder", func(t *testing.T) {
			// errors.Join never produces nil children, but a custom Unwrap() []error can;
			// the nil guard must return "<nil>" rather than panicking
			joined := &testMultiUnwrapError{
				children: []error{errors.New("real"), nil},
			}
			result := format(joined, "app", delims, nil)
			assert.Equal(t, "real; <nil>", result)
		})
	})

	t.Run("Formatters", func(t *testing.T) {
		t.Run("MatchingFuncWins", func(t *testing.T) {
			fmts := []FormatFunc{
				func(err error) (string, bool) {
					return "matched", true
				},
			}
			result := format(errors.New("x"), "app", delims, fmts)
			assert.Equal(t, "matched", result)
		})

		t.Run("LastMatchWins", func(t *testing.T) {
			var called []string
			fmts := []FormatFunc{
				func(err error) (string, bool) {
					called = append(called, "first")
					return "first", true
				},
				func(err error) (string, bool) {
					called = append(called, "last")
					return "last", true
				},
			}
			result := format(errors.New("x"), "app", delims, fmts)
			assert.Equal(t, "last", result)
			assert.Equal(t, []string{"last"}, called, "first func must not be called when last matches")
		})

		t.Run("NoMatchFallsBackToErrorMethod", func(t *testing.T) {
			fmts := []FormatFunc{
				func(err error) (string, bool) {
					return "", false
				},
			}
			result := format(errors.New("plain"), "app", delims, fmts)
			assert.Equal(t, "plain", result)
		})

		t.Run("EmptyChainFallsBackToErrorMethod", func(t *testing.T) {
			result := format(errors.New("bare"), "app", delims, nil)
			assert.Equal(t, "bare", result)
		})
	})
}

func TestFormatError(t *testing.T) {
	t.Run("AppliesCustomFormatFunc", func(t *testing.T) {
		d := New("module")
		RegisterTypedFormatFunc(d, func(e *testCustomError) string {
			return fmt.Sprintf("code=%d", e.Code)
		})
		result := FormatError(d, &testCustomError{Code: 7, Message: "bad"})
		assert.Equal(t, "module: code=7", result)
	})

	t.Run("AppliesCustomFormatter", func(t *testing.T) {
		d := New("module", WithFormatter(FormatterFunc(func(err error, spec FormatSpec) string {
			return "[" + spec.Label + "] " + spec.Apply(err)
		})))
		result := FormatError(d, errors.New("x"))
		assert.Equal(t, "[module] x", result)
	})

	t.Run("ExplicitDefaultDomain", func(t *testing.T) {
		result := FormatError(Default(), errors.New("x"))
		assert.Equal(t, Default().Label()+": x", result)
	})
}
