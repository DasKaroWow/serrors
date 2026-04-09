package serrors

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNew(t *testing.T) {
	t.Run("Isolation", func(t *testing.T) {
		d := New("service")

		err1 := d.Wrap("op", errors.New("something failed"))
		assert.Equal(t, "service: op: something failed", err1.Error())

		// directly constructed *Error with nil Domain uses Default(), not necessarily "service".
		// In this test suite Default() is configured to "service" by TestMain,
		// so err2 also formats with "service", demonstrating the nil-means-default behavior.
		err2 := &Error{Op: "op", Err: errors.New("something failed")}
		assert.Equal(t, Default().Label()+": op: something failed", err2.Error())
	})
}

func TestDomainLabel(t *testing.T) {
	d := New("my-service")
	assert.Equal(t, "my-service", d.Label())
}

func TestDomainRoot(t *testing.T) {
	d := New("service")

	root := d.Root()

	assert.Equal(t, "service", root.Domain.label)
	assert.Nil(t, root.Err)
}

func TestDomainSentinel(t *testing.T) {
	d := New("service")
	s := d.Sentinel("operation")

	assert.Equal(t, "operation", s.Op)
	assert.Nil(t, s.Err)
	assert.Same(t, d, s.Domain)
	assert.Equal(t, "service: operation", s.Error())
	assert.True(t, errors.Is(s, d.Root()))
}

func TestDomainWrap(t *testing.T) {
	t.Run("ReturnsNilWhenAllErrorsNil", func(t *testing.T) {
		d := New("service")
		assert.Nil(t, d.Wrap("op", nil, nil))
	})

	t.Run("ReturnsSingleError", func(t *testing.T) {
		d := New("service")
		cause := errors.New("disk full")
		err := d.Wrap("write", cause)
		assert.Equal(t, "service: write: disk full", err.Error())
		assert.ErrorIs(t, err, d.Root())
	})

	t.Run("JoinsMultipleErrors", func(t *testing.T) {
		d := New("service")
		err := d.Wrap("op", errors.New("first"), errors.New("second"))
		assert.Contains(t, err.Error(), "first")
		assert.Contains(t, err.Error(), "second")
	})

	t.Run("FiltersNilErrors", func(t *testing.T) {
		d := New("service")
		cause := errors.New("real")
		err := d.Wrap("op", nil, cause, nil)
		assert.Equal(t, "service: op: real", err.Error())
	})

	t.Run("BindsToDomain", func(t *testing.T) {
		d := New("service")
		err := d.Wrap("op", errors.New("x"))
		var e *Error
		assert.ErrorAs(t, err, &e)
		assert.Same(t, d, e.Domain)
		assert.Equal(t, "op", e.Op)
	})
}

func TestDomainWrapf(t *testing.T) {
	t.Run("FormatsAndWraps", func(t *testing.T) {
		d := New("service")
		err := d.Wrapf("op", "attempt %d failed", 3)
		assert.Equal(t, "service: op: attempt 3 failed", err.Error())
		assert.ErrorIs(t, err, d.Root())
	})

	t.Run("BindsToDomain", func(t *testing.T) {
		d := New("service")
		err := d.Wrapf("op", "msg")
		var e *Error
		assert.ErrorAs(t, err, &e)
		assert.Same(t, d, e.Domain)
	})
}

func TestDomainWrapWith(t *testing.T) {
	t.Run("AttachesData", func(t *testing.T) {
		d := New("service")
		type ctx struct{ Host string }
		err := d.WrapWith("dial", ctx{"localhost"}, errors.New("refused"))

		var e *Error
		assert.ErrorAs(t, err, &e)
		assert.Equal(t, ctx{"localhost"}, e.Data)
	})

	t.Run("ReturnsNilWhenAllErrorsNil", func(t *testing.T) {
		d := New("service")
		assert.Nil(t, d.WrapWith("op", "data", nil))
	})

	t.Run("BindsToDomain", func(t *testing.T) {
		d := New("service")
		err := d.WrapWith("op", 42, errors.New("x"))
		assert.ErrorIs(t, err, d.Root())
	})
}

func TestDomainWrapWithf(t *testing.T) {
	t.Run("AttachesDataAndFormatsMessage", func(t *testing.T) {
		d := New("service")
		type ctx struct{ Code int }
		err := d.WrapWithf("op", ctx{7}, "attempt %d failed", 1)

		assert.Equal(t, "service: op: attempt 1 failed", err.Error())
		var e *Error
		assert.ErrorAs(t, err, &e)
		assert.Equal(t, ctx{7}, e.Data)
	})

	t.Run("BindsToDomain", func(t *testing.T) {
		d := New("service")
		err := d.WrapWithf("op", nil, "msg")
		assert.ErrorIs(t, err, d.Root())
	})
}

func TestDomainRegisterFormatFunc(t *testing.T) {
	d := New("module")

	d.RegisterFormatFunc(func(err error) (string, bool) {
		if err.Error() == "sentinel" {
			return "formatted-sentinel", true
		}
		return "", false
	})

	err1 := d.Wrap("op", errors.New("sentinel"))
	assert.Equal(t, "module: op: formatted-sentinel", err1.Error())

	// default domain must not use module's formatter
	err2 := Default().Wrap("op", errors.New("sentinel"))
	assert.Equal(t, "service: op: sentinel", err2.Error())

	t.Run("LastMatchWins", func(t *testing.T) {
		d := New("service")
		var called []string
		d.RegisterFormatFunc(func(err error) (string, bool) {
			called = append(called, "first")
			return "first", true
		})
		d.RegisterFormatFunc(func(err error) (string, bool) {
			called = append(called, "last")
			return "last", true
		})
		err := d.Wrap("op", errors.New("x"))
		result := err.Error()
		assert.Equal(t, "service: op: last", result)
		assert.Equal(t, []string{"last"}, called, "first func must not be called when last matches")
	})

	t.Run("UnregisterFormatFunc", func(t *testing.T) {
		d := New("service")
		called := false
		unregister := d.RegisterFormatFunc(func(err error) (string, bool) {
			called = true
			return "", false
		})
		unregister()

		err := d.Wrap("op", errors.New("x"))
		_ = err.Error()
		assert.False(t, called, "unregistered formatter must not be called")
	})

	t.Run("UnregisterOutOfOrder", func(t *testing.T) {
		d := New("service")
		unregister := d.RegisterFormatFunc(func(err error) (string, bool) {
			return "A", true
		})
		_ = d.RegisterFormatFunc(func(err error) (string, bool) {
			return "B", true
		})
		// unregister A while B is still registered
		unregister()
		err := d.Wrap("op", errors.New("x"))
		assert.Equal(t, "service: op: B", err.Error(), "B must remain active after A is unregistered")
	})
}

func TestDomainWith(t *testing.T) {
	t.Run("IsFullCopy", func(t *testing.T) {
		base := New("base")
		base.RegisterFormatFunc(func(err error) (string, bool) {
			if err.Error() == "special" {
				return "formatted-special", true
			}
			return "", false
		})
		child := base.With()
		err := child.Wrap("op", errors.New("special"))
		assert.Contains(t, err.Error(), "formatted-special")
	})

	t.Run("InheritsLabel", func(t *testing.T) {
		base := New("base")
		child := base.With()
		err := child.Wrap("op", errors.New("x"))
		assert.Equal(t, "base: op: x", err.Error())
	})

	t.Run("IndependentRoot", func(t *testing.T) {
		base := New("base")
		child := base.With()
		err := child.Wrap("op", errors.New("x"))
		assert.False(t, errors.Is(err, base.Root()), "With must produce an independent root")
		assert.ErrorIs(t, err, child.Root())
	})

	t.Run("MutationsDoNotAffectOriginal", func(t *testing.T) {
		base := New("base")
		child := base.With()
		child.RegisterFormatFunc(func(err error) (string, bool) { return "child", true })
		err := base.Wrap("op", errors.New("x"))
		assert.NotContains(t, err.Error(), "child")
	})

	t.Run("InheritsFormatters", func(t *testing.T) {
		base := New("base")
		base.RegisterFormatFunc(func(err error) (string, bool) {
			if err.Error() == "special" {
				return "formatted-special", true
			}
			return "", false
		})
		child := base.With(WithFormatFunc(noopFormatFunc))
		err := child.Wrap("op", errors.New("special"))
		assert.Contains(t, err.Error(), "formatted-special")
	})

	t.Run("AddsExtraFormatters", func(t *testing.T) {
		base := New("base")
		child := base.With(WithFormatFunc(func(err error) (string, bool) {
			if err.Error() == "extra" {
				return "extra-formatted", true
			}
			return "", false
		}))
		err1 := child.Wrap("op", errors.New("extra"))
		assert.Contains(t, err1.Error(), "extra-formatted")
		// base does not see child's formatter
		err2 := base.Wrap("op", errors.New("extra"))
		assert.Contains(t, err2.Error(), "extra")
		assert.NotContains(t, err2.Error(), "extra-formatted")
	})

	t.Run("RenamesLabelWithoutIsALink", func(t *testing.T) {
		base := New("base")
		child := base.With(WithLabel("renamed"))
		err := child.Wrap("op", errors.New("x"))
		assert.Equal(t, "renamed: op: x", err.Error())
		assert.False(t, errors.Is(err, base.Root()), "With(WithLabel) must not establish an is-a link")
	})

	t.Run("InheritsDelimitersAndFormatter", func(t *testing.T) {
		base := New("app",
			WithDelimiters(Delimiters{Label: " | ", Part: " > ", Join: " & "}),
			WithFormatter(FormatterFunc(func(err error, spec FormatSpec) string {
				return fmt.Sprintf("<%s>%s", spec.Label, spec.Apply(err))
			})),
		)
		child := base.With()
		err := child.Wrap("op", errors.New("x"))
		assert.Equal(t, "<app>x", err.Error())
	})
}

func TestDomainSub(t *testing.T) {
	t.Run("ErrorsIsMatchesParentRoot", func(t *testing.T) {
		parent := New("parent")
		child := parent.Sub("child")
		err := child.Wrap("op", errors.New("x"))
		assert.ErrorIs(t, err, child.Root())
		assert.ErrorIs(t, err, parent.Root(), "Sub error must match parent root")
	})

	t.Run("InheritsFormatters", func(t *testing.T) {
		parent := New("parent")
		parent.RegisterFormatFunc(func(err error) (string, bool) {
			if err.Error() == "sentinel" {
				return "formatted-sentinel", true
			}
			return "", false
		})
		child := parent.Sub("child")
		err := child.Wrap("op", errors.New("sentinel"))
		assert.Contains(t, err.Error(), "formatted-sentinel")
	})

	t.Run("TransitiveIsCheck", func(t *testing.T) {
		root := New("root")
		child := root.Sub("child")
		grandchild := child.Sub("grandchild")
		err := grandchild.Wrap("op", errors.New("x"))
		assert.ErrorIs(t, err, grandchild.Root())
		assert.ErrorIs(t, err, child.Root())
		assert.ErrorIs(t, err, root.Root())
	})

	t.Run("SentinelMatchesAncestorRoot", func(t *testing.T) {
		parent := New("parent")
		child := parent.Sub("child")
		err := child.Sentinel("op")
		assert.ErrorIs(t, err, parent.Root())
	})

	t.Run("AppliesOptions", func(t *testing.T) {
		parent := New("parent")
		child := parent.Sub("child", WithLabelDelimiter(" => "), WithFormatFunc(func(err error) (string, bool) {
			return "custom", true
		}))
		assert.Equal(t, " => ", child.delimiters.Label)
		err := child.Wrap("op", errors.New("x"))
		assert.Contains(t, err.Error(), "custom")
	})

	t.Run("InheritsDelimitersAndFormatter", func(t *testing.T) {
		base := New("base",
			WithDelimiters(Delimiters{Label: " | ", Part: " > ", Join: " & "}),
			WithFormatter(FormatterFunc(func(err error, spec FormatSpec) string {
				return fmt.Sprintf("<%s>%s", spec.Label, spec.Apply(err))
			})),
		)
		child := base.Sub("child")
		err := child.Wrap("batch", errors.New("first"), errors.New("second"))
		assert.Equal(t, "<child>first & second", err.Error())
		assert.ErrorIs(t, err, base.Root())
	})
}

func TestDomainContains(t *testing.T) {
	t.Run("ReturnsTrueForOwnError", func(t *testing.T) {
		d := New("service")
		err := d.Wrap("op", errors.New("x"))
		assert.True(t, d.Contains(err))
	})

	t.Run("ReturnsFalseForForeignError", func(t *testing.T) {
		d := New("service")
		other := New("other")
		err := other.Wrap("op", errors.New("x"))
		assert.False(t, d.Contains(err))
	})

	t.Run("ReturnsTrueForSubDomainError", func(t *testing.T) {
		parent := New("parent")
		child := parent.Sub("child")
		err := child.Wrap("op", errors.New("x"))
		assert.True(t, parent.Contains(err))
	})

	t.Run("ReturnsFalseForPlainError", func(t *testing.T) {
		d := New("service")
		assert.False(t, d.Contains(errors.New("plain")))
	})

	t.Run("ReturnsFalseForNil", func(t *testing.T) {
		d := New("service")
		assert.False(t, d.Contains(nil))
	})
}

func TestRegisterTypedFormatFunc(t *testing.T) {
	t.Run("FormatsMatchingType", func(t *testing.T) {
		d := New("service")
		RegisterTypedFormatFunc(d, func(e *testCustomError) string {
			return fmt.Sprintf("typed[%d]", e.Code)
		})
		err := d.Wrap("op", &testCustomError{Code: 5, Message: "boom"})
		assert.Equal(t, "service: op: typed[5]", err.Error())
	})

	t.Run("IgnoresNonMatchingType", func(t *testing.T) {
		d := New("service")
		called := false
		RegisterTypedFormatFunc(d, func(e *testCustomError) string {
			called = true
			return "typed"
		})
		err := d.Wrap("op", errors.New("plain"))
		_ = err.Error()
		assert.False(t, called)
	})

	t.Run("HandlesNilPointerAfterAssertion", func(t *testing.T) {
		d := New("service")
		var receivedErr *testCustomError
		RegisterTypedFormatFunc(d, func(e *testCustomError) string {
			receivedErr = e
			if e == nil {
				return "nil-pointer"
			}
			return "non-nil"
		})

		var nilCustomErr *testCustomError = nil

		err := d.Wrap("op", nilCustomErr)
		formatted := err.Error()

		assert.NotNil(t, err)
		assert.Nil(t, receivedErr)
		assert.Contains(t, formatted, "nil-pointer")
	})

	t.Run("WorksWithUnregister", func(t *testing.T) {
		d := New("service")
		unregister := RegisterTypedFormatFunc(d, func(e *testCustomError) string {
			return "formatted"
		})

		err := d.Wrap("op", &testCustomError{Code: 1, Message: "test"})
		assert.Contains(t, err.Error(), "formatted")

		unregister()

		err = d.Wrap("op", &testCustomError{Code: 2, Message: "test"})
		assert.NotContains(t, err.Error(), "formatted")
		assert.Contains(t, err.Error(), "custom[2]") // falls back to Error()
	})

	t.Run("MultipleFormattersForSameType", func(t *testing.T) {
		d := New("service")
		RegisterTypedFormatFunc(d, func(e *testCustomError) string {
			if e.Code == 1 {
				return "first-formatter"
			}
			return fmt.Sprintf("first[%d]", e.Code)
		})
		RegisterTypedFormatFunc(d, func(e *testCustomError) string {
			return "second-formatter"
		})

		err := d.Wrap("op", &testCustomError{Code: 1, Message: "test"})
		formatted := err.Error()

		// last registered formatter wins
		assert.Contains(t, formatted, "second-formatter")
		assert.NotContains(t, formatted, "first-formatter")
	})

	t.Run("WithDifferentErrorType", func(t *testing.T) {
		d := New("service")
		RegisterTypedFormatFunc(d, func(e *testServiceError) string {
			source := "client"
			if e.Server {
				source = "server"
			}
			return fmt.Sprintf("%s (source=%s, code=%d)", e.Reason, source, e.Code)
		})

		err := d.Wrap("connect", &testServiceError{
			Code:   404,
			Reason: "NOT_FOUND",
			Server: true,
		})
		formatted := err.Error()

		assert.Contains(t, formatted, "NOT_FOUND")
		assert.Contains(t, formatted, "source=server")
		assert.Contains(t, formatted, "code=404")
	})
}
