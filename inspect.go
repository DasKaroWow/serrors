package serrors

import (
	"errors"
)

// Walk calls fn for each *[Error] in the error chain, outermost first.
// Return false from fn to stop the walk early.
// Walk is the building block for custom chain inspection; use [AnyDataAs] or
// [AllDataAs] for the common cases of finding typed Data values.
func Walk(err error, fn func(*Error) bool) {
	var e *Error
	for errors.As(err, &e) {
		if !fn(e) {
			return
		}
		err = e.Err
	}
}

// AsError extracts the first *[Error] from the chain and reports whether one was found.
// It is a convenience wrapper around [errors.As] for the common case of inspecting
// [Error.Op], [Error.Data], or [Error.Domain] from a wrapped error.
func AsError(err error) (*Error, bool) {
	var e *Error
	ok := errors.As(err, &e)
	return e, ok
}

// AnyDataAs returns the first Data value in the chain that is assignable to T,
// searching from outermost to innermost, and reports whether one was found.
// It skips *[Error] nodes whose Data is not assignable to T.
// Use [AllDataAs] to collect matching Data from every layer.
// T can be interface{} to collect any non-nil Data values regardless of type.
func AnyDataAs[T any](err error) (T, bool) {
	var result T
	var found bool
	Walk(err, func(e *Error) bool {
		if v, ok := e.Data.(T); ok {
			result = v
			found = true
			return false
		}
		return true // continue
	})
	return result, found
}

// AllDataAs walks the error chain and returns the Data value from every *[Error]
// node whose Data is assignable to T, ordered from outermost to innermost.
// It is the typed counterpart of [AnyDataAs] for collecting Data from all layers.
// T can be interface{} to collect all non-nil Data values regardless of type.
func AllDataAs[T any](err error) []T {
	var results []T
	Walk(err, func(e *Error) bool {
		if v, ok := e.Data.(T); ok {
			results = append(results, v)
		}
		return true
	})
	return results
}
