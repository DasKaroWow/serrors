package serrors

import (
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
)

// testServiceError simulates a structured protocol error for testing the formatter.
type testServiceError struct {
	Code    int
	Reason  string
	Server  bool
	Recover bool
}

func (e *testServiceError) Error() string {
	return fmt.Sprintf("Exception (%d) Reason: %q", e.Code, e.Reason)
}

// formatServiceError is the FormatterFunc registered in TestMain, stored so that
// TestReset can restore global state after calling Reset.
var formatServiceError FormatFunc = func(err error) (string, bool) {
	svcErr, ok := err.(*testServiceError)
	if !ok || svcErr == nil {
		return "", false
	}
	source := "client"
	if svcErr.Server {
		source = "server"
	}
	return fmt.Sprintf("%s (source=%s, code=%d, recoverable=%v)",
		svcErr.Reason, source, svcErr.Code, svcErr.Recover), true
}

func TestMain(m *testing.M) {
	SetDefault(New("service", WithFormatFunc(formatServiceError)))
	os.Exit(m.Run())
}

func TestDefault(t *testing.T) {
	// Default() returns the same domain every time without SetDefault
	assert.Same(t, Default(), Default())
	// errors from the default domain match Default().Root()
	err := Wrap("op", errors.New("x"))
	assert.ErrorIs(t, err, Default().Root())
}

func TestSetDefault(t *testing.T) {
	original := Default()
	t.Cleanup(func() { SetDefault(original) })

	other := New("other")
	SetDefault(other)
	assert.Same(t, other, Default())

	// package-level functions now delegate to other
	err := Wrap("op", errors.New("x"))
	assert.ErrorIs(t, err, other.Root())

	// errors from the new default domain do NOT match the old domain's root
	assert.NotErrorIs(t, err, original.Root())

	// atomic: concurrent reads are safe
	var p atomic.Pointer[Domain]
	p.Store(Default())
	assert.Same(t, other, p.Load())
}

func TestSetDefaultNilPanics(t *testing.T) {
	assert.PanicsWithValue(t, "serrors: SetDefault: nil domain", func() {
		SetDefault(nil)
	})
}

func TestReset(t *testing.T) {
	original := Default()
	t.Cleanup(func() { SetDefault(original) })

	Reset()

	// Reset replaces the domain entirely:
	// label reverts to defaultLabel, all config cleared
	assert.Equal(t, defaultLabel, Default().Label())
	assert.NotSame(t, original, Default())
}

func TestSentinel(t *testing.T) {
	err := Sentinel("test-op")
	assert.Equal(t, "test-op", err.Op)
	assert.ErrorIs(t, err, Default().Root())
}

func TestWrap(t *testing.T) {
	t.Run("WithFormattedError", func(t *testing.T) {
		svcErr := &testServiceError{
			Code:    320,
			Reason:  "CONNECTION_FORCED",
			Server:  true,
			Recover: true,
		}
		wrapped := Wrap("close connection", svcErr)

		assert.NotNil(t, wrapped)
		wrappedErr, ok := wrapped.(*Error)
		assert.True(t, ok)
		assert.Equal(t, "close connection", wrappedErr.Op)
		assert.Equal(t, svcErr, wrappedErr.Err)

		errStr := wrapped.Error()
		assert.Contains(t, errStr, "CONNECTION_FORCED")
	})

	t.Run("WithGenericError", func(t *testing.T) {
		originalErr := errors.New("test error")
		wrapped := Wrap("test operation", originalErr)

		assert.NotNil(t, wrapped)
		operationErr, ok := wrapped.(*Error)
		assert.True(t, ok)
		assert.Equal(t, "test operation", operationErr.Op)
		assert.Equal(t, originalErr, operationErr.Err)
	})

	t.Run("WithNilError", func(t *testing.T) {
		wrapped := Wrap("test operation", nil)
		assert.Nil(t, wrapped)
	})

	t.Run("WithMultipleErrors", func(t *testing.T) {
		errA := errors.New("first error")
		errB := errors.Join(
			errors.New("second error"),
			errors.New("third error"),
			errors.New("fourth error"),
		)
		errC := &Error{
			Op: "fifth error",
			Err: &testServiceError{
				Code:    123,
				Reason:  "ERROR",
				Server:  true,
				Recover: false,
			},
		}
		errD := (error)(nil) // nil error to be filtered out

		err := Wrap("multiple failures", errA, errB, errC, errD)

		assert.NotNil(t, err)
		wrappedErr, ok := err.(*Error)
		assert.True(t, ok)
		assert.Equal(t, "multiple failures", wrappedErr.Op)
		assert.NotNil(t, wrappedErr.Err)

		unwrapped := wrappedErr.Unwrap()
		var joined interface{ Unwrap() []error }
		assert.True(t, errors.As(unwrapped, &joined))
		errs := joined.Unwrap()
		assert.Len(t, errs, 3)
		assert.ErrorIs(t, errA, errs[0])
		assert.ErrorIs(t, errB, errs[1])
		assert.ErrorIs(t, errC, errs[2])

		var errStr string
		{
			errStr += "service"
			errStr += ": "
			errStr += "multiple failures"
			errStr += ": "
			errStr += "first error"
			errStr += "; "
			errStr += "second error; third error; fourth error"
			errStr += "; "
			errStr += "fifth error"
			errStr += ": "
			errStr += "ERROR (source=server, code=123, recoverable=false)"
		}
		assert.Equal(t, errStr, err.Error())
	})

	t.Run("WithSentinelErrorChaining", func(t *testing.T) {
		errBase := &Error{}
		errOperation := &Error{Op: "operation", Err: errBase}
		errOperationClosed := &Error{Op: "operation closed", Err: errOperation}

		err := Wrap("close operation", errOperationClosed)

		assert.ErrorIs(t, err, errOperationClosed)
		assert.ErrorIs(t, err, errOperation)
		assert.ErrorIs(t, err, errBase)
	})

	t.Run("BindsDomain", func(t *testing.T) {
		d := New("bound")
		err := d.Wrap("op", errors.New("x"))
		typedErr, ok := err.(*Error)
		assert.True(t, ok)
		assert.Same(t, d, typedErr.Domain)
	})
}

func TestWrapf(t *testing.T) {
	t.Run("FormatsErrorMessage", func(t *testing.T) {
		wrapped := Wrapf("database", "failed to connect to %s:%d", "localhost", 5432)

		assert.NotNil(t, wrapped)
		wrappedErr, ok := wrapped.(*Error)
		assert.True(t, ok)
		assert.Equal(t, "database", wrappedErr.Op)

		errStr := wrapped.Error()
		assert.Contains(t, errStr, "failed to connect to localhost:5432")
	})

	t.Run("WithErrorWrapping", func(t *testing.T) {
		baseErr := errors.New("connection refused")
		wrapped := Wrapf("database", "failed to connect: %w", baseErr)

		assert.NotNil(t, wrapped)
		assert.ErrorIs(t, wrapped, baseErr)

		errStr := wrapped.Error()
		assert.Contains(t, errStr, "failed to connect")
		assert.Contains(t, errStr, "connection refused")
	})

	t.Run("WithMultipleFormatArgs", func(t *testing.T) {
		wrapped := Wrapf("api", "request failed: status=%d, method=%s, path=%s", 404, "GET", "/users/123")

		errStr := wrapped.Error()
		assert.Contains(t, errStr, "status=404")
		assert.Contains(t, errStr, "method=GET")
		assert.Contains(t, errStr, "path=/users/123")
	})

	t.Run("WithEmptyFormat", func(t *testing.T) {
		wrapped := Wrapf("op", "")

		assert.NotNil(t, wrapped)
		wrappedErr, ok := wrapped.(*Error)
		assert.True(t, ok)
		assert.Equal(t, "op", wrappedErr.Op)
	})

	t.Run("DomainWrapf", func(t *testing.T) {
		d := New("custom")
		wrapped := d.Wrapf("operation", "failed with code %d", 42)

		assert.NotNil(t, wrapped)
		wrappedErr, ok := wrapped.(*Error)
		assert.True(t, ok)
		assert.Same(t, d, wrappedErr.Domain)

		errStr := wrapped.Error()
		assert.Contains(t, errStr, "custom")
		assert.Contains(t, errStr, "operation")
		assert.Contains(t, errStr, "failed with code 42")
	})

	t.Run("WithNoArgs", func(t *testing.T) {
		wrapped := Wrapf("op", "simple message")

		errStr := wrapped.Error()
		assert.Contains(t, errStr, "simple message")
	})
}

func TestWrapWith(t *testing.T) {
	t.Run("StoresData", func(t *testing.T) {
		type ConnCtx struct {
			Host    string
			Attempt int
		}
		ctx := ConnCtx{"localhost", 3}
		err := WrapWith("dial", ctx, errors.New("refused"))

		var e *Error
		require := assert.New(t)
		require.True(errors.As(err, &e))
		require.Equal(ctx, e.Data)
	})

	t.Run("DataExcludedFromErrorString", func(t *testing.T) {
		type ConnCtx struct{ Host string }
		err := WrapWith("dial", ConnCtx{"db.internal"}, errors.New("refused"))

		assert.NotContains(t, err.Error(), "db.internal")
		assert.Contains(t, err.Error(), "dial")
		assert.Contains(t, err.Error(), "refused")
	})

	t.Run("NilDataBehavesLikeWrap", func(t *testing.T) {
		err := WrapWith("op", nil, errors.New("x"))

		var e *Error
		assert.True(t, errors.As(err, &e))
		assert.Nil(t, e.Data)
		assert.Equal(t, Wrap("op", errors.New("x")).Error(), err.Error())
	})

	t.Run("AllNilErrorsReturnsNil", func(t *testing.T) {
		type ConnCtx struct{ Host string }
		err := WrapWith("op", ConnCtx{"h"}, nil)
		assert.Nil(t, err)
	})

	t.Run("BindsDomain", func(t *testing.T) {
		d := New("module")
		err := d.WrapWith("op", "some-data", errors.New("x"))

		var e *Error
		assert.True(t, errors.As(err, &e))
		assert.Same(t, d, e.Domain)
		assert.Equal(t, "some-data", e.Data)
	})

	t.Run("ErrorIsChainPreserved", func(t *testing.T) {
		type ConnCtx struct{ Host string }
		sentinel := Default().Sentinel("connection")
		err := WrapWith("dial", ConnCtx{"h"}, sentinel)

		assert.ErrorIs(t, err, sentinel)
		assert.ErrorIs(t, err, Default().Root())
	})
}

func TestWrapWithf(t *testing.T) {
	t.Run("StoresDataAndFormatsMessage", func(t *testing.T) {
		type ReqCtx struct{ Method, Path string }
		ctx := ReqCtx{"GET", "/users"}
		err := WrapWithf("http", ctx, "status %d", 404)

		var e *Error
		assert.True(t, errors.As(err, &e))
		assert.Equal(t, ctx, e.Data)
		assert.Contains(t, err.Error(), "status 404")
		assert.NotContains(t, err.Error(), "/users")
	})

	t.Run("DomainWrapWithf", func(t *testing.T) {
		d := New("service")
		type ReqCtx struct{ Status int }
		err := d.WrapWithf("request", ReqCtx{503}, "upstream %s", "unavailable")

		var e *Error
		assert.True(t, errors.As(err, &e))
		assert.Same(t, d, e.Domain)
		assert.Equal(t, ReqCtx{503}, e.Data)
		assert.Contains(t, err.Error(), "upstream unavailable")
	})
}

func TestRegisterFormatFunc(t *testing.T) {
	called := false
	unregister := RegisterFormatFunc(func(err error) (string, bool) {
		called = true
		return "", false
	})
	unregister()

	err := &Error{Op: "op", Err: errors.New("some error")}
	_ = err.Error()
	assert.False(t, called, "unregistered formatter must not be called")
}
