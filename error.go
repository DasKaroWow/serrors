package serrors

import (
	"errors"
	"fmt"
)

// Error is the structured error type produced by this package.
// It contains operation context and supports error chaining.
// Use [errors.As] to inspect the Op, Data, and Domain fields for operation context.
//
// Errors are formatted compactly in a single line:
//
//	"error: operation: <underlying error>"
//
// When multiple errors are joined, they are separated by semicolons:
//
//	"error: operation: <first error>; <second error>; <third error>"
//
// The Data field is intentionally excluded from the string representation;
// use [LogAttrs] or a direct type assertion on Data to access it.
//
// # Construction
//
// *Error values are normally created through the package API:
//
//   - [Domain.Sentinel]: creates a named sentinel bound to a domain.
//   - [Domain.Wrap], [Domain.Wrapf], [Domain.WrapWith], [Domain.WrapWithf]: wraps errors.
//   - [Error.Derive]: creates a child sentinel in the same domain.
//
// Direct struct construction (&Error{...}) is also valid. When the Domain field is set
// explicitly, the error behaves exactly as if produced by the package API.
// A nil Domain follows the nil-means-default convention: [Default]() is used at the
// time Error() or errors.Is is called. This matches the behavior of standard library
// types such as [net/http.Client].
//
// The only valid use of a bare *Error variable without setting Domain is as an [errors.As] target:
//
//	var e *Error
//	if errors.As(err, &e) { ... }
type Error struct {
	// Op is the operation/operator/component that failed.
	Op string
	// Err is the underlying error.
	Err error
	// Data is optional structured context; nil for sentinels and plain Wrap calls.
	// Attach via [Domain.WrapWith] or [Domain.WrapWithf].
	// Retrieve via [LogAttrs] (slog-friendly, walks the chain) or a direct type assertion.
	// Common types: a domain struct, [][log/slog.Attr], or any [log/slog.LogValuer].
	Data any

	// Domain is the domain this error belongs to.
	// nil means use [Default]() at the time Error() or errors.Is is called.
	// All errors produced by the package API always have a non-nil Domain.
	Domain *Domain
}

// Derive creates a new *[Error] sentinel that is a direct child of e, bound to the same domain.
// Unlike [Error.Detail], the result is a full *[Error] value, so callers can inspect
// its Op field via [errors.As] and it participates in the same domain chain-walk
// formatting as its parent.
//
// Example:
//
//	var ErrService  = domain.Sentinel("service")
//	var ErrServiceClosed = ErrService.Derive("closed")
//	// ErrServiceClosed.Error() == "label: service: closed"
//	// errors.Is(ErrServiceClosed, ErrService) == true
func (e *Error) Derive(op string) *Error {
	// e.Data is not copied: Derive produces a sentinel definition,
	// not a wrap-time instance, sentinels never carry instance data;
	// Data is set at wrap time via WrapWith*() when needed
	return &Error{Op: op, Err: e, Domain: e.Domain}
}

// Detail creates a plain leaf error that wraps e with the given message.
// The result is a standard error, not *[Error]; use [Error.Derive] when a typed sentinel is needed.
// See [Error.Detailf] for the full design rationale of the return type and delimiter handling.
//
// Example:
//
//	var ErrService = domain.Sentinel("service")
//	return ErrService.Detail("connection refused")
func (e *Error) Detail(msg string) error {
	var delim string
	if e.Domain == nil {
		delim = defaultPartDelimiter
	} else {
		e.Domain.mu.RLock()
		delim = e.Domain.delimiters.Part
		e.Domain.mu.RUnlock()
	}
	return fmt.Errorf("%w"+delim+"%s", e, msg)
}

// Detailf creates a plain leaf error that wraps e with a formatted message.
// Delegates to [fmt.Errorf], so %w is fully supported: any error wrapped with %w
// is reachable via [errors.Is] and [errors.As] from the result.
// The result is a standard error, not *[Error]; use [Error.Derive] when a typed sentinel is needed.
//
// # Design Note
//
// The return type is error, not *[Error], for two reasons:
//  1. Storing the message in [Error.Op] would misuse a field that is structurally an
//     operation name; [errors.As] traversal would surface it where an op is expected.
//  2. The implementation delegates to [fmt.Errorf], which returns *fmt.wrapError.
//     Returning *[Error] from that path requires reimplementing %w from scratch.
//
// The delimiter is read from the domain and baked into the format string at call time.
// This is not a practical concern: domain delimiters are immutable after construction.
//
// Example:
//
//	var ErrService = domain.Sentinel("service")
//	return ErrService.Detailf("connection to %q refused after %d retries", host, n)
//
//	// inner error is also wrapped and reachable via errors.Is:
//	return ErrService.Detailf("operation failed: %w", pkgErr)
func (e *Error) Detailf(format string, args ...any) error {
	// the format is composed here to allow passed args to wrap errors
	// with %w and be included in the result of errors.Is and errors.As
	var delim string
	if e.Domain == nil {
		delim = defaultPartDelimiter
	} else {
		e.Domain.mu.RLock()
		delim = e.Domain.delimiters.Part
		e.Domain.mu.RUnlock()
	}
	format = "%w" + delim + format
	args = append([]any{e}, args...)
	return fmt.Errorf(format, args...)
}

// Error implements the error interface. See the [Error] type for the format.
func (e *Error) Error() string {
	domain := e.Domain
	if domain == nil {
		domain = Default()
	}

	return formatError(e, domain.config())
}

// Unwrap returns the underlying error (single unwrap).
func (e *Error) Unwrap() error {
	return e.Err
}

// Is makes any *Error compare equal to the root sentinel of its domain and,
// for Sub domains, to any ancestor domain root in the chain.
// This ensures errors.Is(err, ErrSomeRoot) returns true for any *Error belonging to
// the same domain or a Sub-derived descendant domain.
func (e *Error) Is(target error) bool {
	if e == nil || target == nil {
		return false
	}

	domain := e.Domain
	if domain == nil {
		domain = Default()
	}

	// root-chain walk: assumes an acyclic chain; no cycle detection is performed,
	// for standalone domains (New or With), root.Err is nil and the walk terminates
	// in one step, for Sub/WithBase domains, root.Err links to the parent root,
	// so ancestor roots are also matched
	for current := domain.root; current != nil; {
		if target == current {
			return true
		}
		// manual type assertion is used here (not errors.Is)
		// to avoid infinite recursion back into this method
		next, ok := current.Err.(*Error)
		if !ok {
			break
		}
		current = next
	}

	// fallback: delegate to the wrapped error chain
	// (e.Err is used to avoid recursion into Is)
	return errors.Is(e.Err, target)
}
