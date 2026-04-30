package serrors

import (
	"sync/atomic"
)

// defaultLabel is the fallback label for the default domain.
// It should always be overridden with a meaningful application or package name via
// [SetDefault] or [New] (e.g. serrors.SetDefault(serrors.New("my-app"))).
const defaultLabel = "error"

var defaultDomain atomic.Pointer[Domain]

func init() { defaultDomain.Store(New(defaultLabel)) }

// Default returns the current default domain.
// All package-level functions (Wrap, RegisterFormatFunc, etc ...) delegate to it.
//
// Note: the returned pointer may become stale if [SetDefault] or [Reset] is
// subsequently called; callers that store the result must account for this.
func Default() *Domain {
	return defaultDomain.Load()
}

// SetDefault replaces the default domain used by all package-level functions.
// It panics if d is nil.
// After calling SetDefault, use Default().Root() to obtain the active default's root sentinel.
func SetDefault(d *Domain) {
	if d == nil {
		panic("serrors: SetDefault: nil domain")
	}
	defaultDomain.Store(d)
}

// Reset replaces the default domain with a fresh [New](defaultLabel) instance,
// clearing all configuration including label, formatters, and delimiters.
// After Reset, the default domain is equivalent to the initial package state.
//
// NOTE: Intended for use in tests only. Must not be called in parallel tests,
// as it replaces the global default domain and will race with goroutines that
// concurrently read or write it.
//
// NOTE: Reset does not affect *[Error] values already in existence. Errors produced
// by the old default domain retain their Domain pointer and continue to match the
// old domain root.
func Reset() {
	SetDefault(New(defaultLabel))
}

// Sentinel calls Sentinel on the default domain.
func Sentinel(op string) *Error {
	return Default().Sentinel(op)
}

// Wrap calls Wrap on the default domain.
// If all provided errors are nil, Wrap returns nil (consistent with the behavior of [errors.Join]).
func Wrap(op string, errs ...error) error {
	return Default().Wrap(op, errs...)
}

// Wrapf calls Wrapf on the default domain.
// This is equivalent to Wrap(op, fmt.Errorf(format, args...)).
func Wrapf(op string, format string, args ...any) error {
	return Default().Wrapf(op, format, args...)
}

// WrapWith calls [Domain.WrapWith] on the default domain.
// See [Domain.WrapWith] for the semantics and conventions of data.
// If all provided errors are nil, WrapWith returns nil.
func WrapWith(op string, data any, errs ...error) error {
	return Default().WrapWith(op, data, errs...)
}

// WrapWithf calls [Domain.WrapWithf] on the default domain.
// See [Domain.WrapWithf] for the semantics and conventions of data.
func WrapWithf(op string, data any, format string, args ...any) error {
	return Default().WrapWithf(op, data, format, args...)
}

// RegisterFormatFunc calls RegisterFormatFunc on the default domain.
// It returns a cleanup function that removes the formatter when called.
func RegisterFormatFunc(fn FormatFunc) func() {
	return Default().RegisterFormatFunc(fn)
}
