package serrors

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestWalk(t *testing.T) {
	t.Run("FullWalk", func(t *testing.T) {
		d := New("service")
		inner := d.Wrap("inner", errors.New("root cause"))
		outer := d.Wrap("outer", inner)
		var ops []string
		Walk(outer, func(e *Error) bool {
			ops = append(ops, e.Op)
			return true
		})
		assert.Equal(t, []string{"outer", "inner"}, ops)
	})

	t.Run("EarlyStop", func(t *testing.T) {
		d := New("service")
		inner := d.Wrap("inner", errors.New("root cause"))
		outer := d.Wrap("outer", inner)
		var ops []string
		Walk(outer, func(e *Error) bool {
			ops = append(ops, e.Op)
			return false // stop after first
		})
		assert.Equal(t, []string{"outer"}, ops)
	})

	t.Run("ForeignErrorNotVisited", func(t *testing.T) {
		var visited int
		Walk(errors.New("plain"), func(_ *Error) bool {
			visited++
			return true
		})
		assert.Equal(t, 0, visited)
	})

	t.Run("NilErrorNotVisited", func(t *testing.T) {
		var visited int
		Walk(nil, func(_ *Error) bool {
			visited++
			return true
		})
		assert.Equal(t, 0, visited)
	})
}

func TestAsError(t *testing.T) {
	t.Run("ReturnsTrueForPackageError", func(t *testing.T) {
		d := New("service")
		err := d.Wrap("op", errors.New("x"))
		e, ok := AsError(err)
		assert.True(t, ok)
		assert.Equal(t, "op", e.Op)
	})

	t.Run("ReturnsFalseForForeignError", func(t *testing.T) {
		e, ok := AsError(errors.New("plain"))
		assert.False(t, ok)
		assert.Nil(t, e)
	})

	t.Run("ReturnsFalseForNil", func(t *testing.T) {
		e, ok := AsError(nil)
		assert.False(t, ok)
		assert.Nil(t, e)
	})

	t.Run("Domain", func(t *testing.T) {
		t.Run("AvailableForPackageError", func(t *testing.T) {
			d := New("service")
			err := d.Wrap("op", errors.New("x"))
			e, ok := AsError(err)
			assert.True(t, ok)
			assert.Same(t, d, e.Domain)
		})

		t.Run("NotAvailableForForeignError", func(t *testing.T) {
			e, ok := AsError(errors.New("plain"))
			assert.False(t, ok)
			assert.Nil(t, e)
		})

		t.Run("NotAvailableForNilError", func(t *testing.T) {
			e, ok := AsError(nil)
			assert.False(t, ok)
			assert.Nil(t, e)
		})

		t.Run("WorksThroughWrapChain", func(t *testing.T) {
			d := New("service")
			inner := d.Wrap("inner", errors.New("x"))
			outer := d.Wrap("outer", inner)
			e, ok := AsError(outer)
			assert.True(t, ok)
			assert.Same(t, d, e.Domain)
		})
	})
}

func TestAnyDataAs(t *testing.T) {
	t.Run("ReturnsFirstMatchingType", func(t *testing.T) {
		d := New("service")
		err := d.WrapWith("op", "payload", errors.New("x"))
		v, ok := AnyDataAs[string](err)
		assert.True(t, ok)
		assert.Equal(t, "payload", v)
	})

	t.Run("ReturnsFalseWhenNoMatch", func(t *testing.T) {
		d := New("service")
		err := d.WrapWith("op", 42, errors.New("x"))
		_, ok := AnyDataAs[string](err)
		assert.False(t, ok)
	})

	t.Run("ReturnsFalseForForeignError", func(t *testing.T) {
		_, ok := AnyDataAs[string](errors.New("plain"))
		assert.False(t, ok)
	})

	t.Run("ReturnsFalseForNilError", func(t *testing.T) {
		_, ok := AnyDataAs[string](nil)
		assert.False(t, ok)
	})

	t.Run("SkipsNonMatchingNodesAndFindsInner", func(t *testing.T) {
		d := New("service")
		inner := d.WrapWith("inner", "inner-str", errors.New("x"))
		outer := d.WrapWith("outer", 42, inner) // int, not string
		v, ok := AnyDataAs[string](outer)
		assert.True(t, ok)
		assert.Equal(t, "inner-str", v)
	})
}

func TestAllDataAs(t *testing.T) {
	t.Run("CollectsMatchingTypes", func(t *testing.T) {
		d := New("service")
		inner := d.WrapWith("inner", "inner-str", errors.New("x"))
		outer := d.WrapWith("outer", "outer-str", inner)
		result := AllDataAs[string](outer)
		assert.Equal(t, []string{"outer-str", "inner-str"}, result)
	})

	t.Run("SkipsNonMatchingTypes", func(t *testing.T) {
		d := New("service")
		inner := d.WrapWith("inner", 42, errors.New("x"))
		outer := d.WrapWith("outer", "outer-data", inner)
		result := AllDataAs[string](outer)
		assert.Equal(t, []string{"outer-data"}, result)
	})

	t.Run("ReturnsNilWhenNoMatch", func(t *testing.T) {
		d := New("service")
		err := d.Wrap("op", errors.New("x"))
		result := AllDataAs[string](err)
		assert.Nil(t, result)
	})

	t.Run("ReturnsNilForForeignError", func(t *testing.T) {
		result := AllDataAs[string](errors.New("plain"))
		assert.Nil(t, result)
	})

	t.Run("ReturnsNilForNilError", func(t *testing.T) {
		result := AllDataAs[string](nil)
		assert.Nil(t, result)
	})
}
