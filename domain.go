package serrors

import (
	"errors"
	"fmt"
	"sync"
)

// Domain holds the label and formatter chain for an isolated error domain.
// Use [New] to create an independent instance; use the package-level functions
// to operate on the shared default domain.
type Domain struct {
	root *Error

	label         string
	delimiters    Delimiters
	formatter     Formatter
	formatters    []formatEntry
	formattersSeq uint

	mu sync.RWMutex
}

// New creates a new Domain with the given label and optional configuration [Option]s.
// Options are applied in order; later options for the same field overwrite earlier ones.
//
// An empty label is valid: [DefaultFormatter] will omit the label prefix entirely,
// producing "op: underlying" instead of "label: op: underlying".
// Prefer a non-empty label for the default domain to avoid ambiguous output.
func New(label string, opts ...Option) *Domain {
	domain := &Domain{label: label, delimiters: defaultDelimiters()}
	domain.root = &Error{Domain: domain}
	for _, opt := range opts {
		opt(domain)
	}
	return domain
}

// Label returns the current label for this domain.
func (d *Domain) Label() string {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.label
}

// config captures the domain's formatting state under a single RLock.
func (d *Domain) config() formatConfig {
	d.mu.RLock()
	defer d.mu.RUnlock()

	formatters := make([]FormatFunc, len(d.formatters))
	for i, f := range d.formatters {
		formatters[i] = f.fn
	}

	return formatConfig{
		label:      d.label,
		delimiters: d.delimiters,
		formatter:  d.formatter,
		formatters: formatters,
	}
}

// Root returns the root sentinel error for this domain.
// All *[Error] values created through this domain match it via [errors.Is].
//
// NOTE: The root sentinel is intended for [errors.Is] matching. Calling Error() on it
// directly produces a minimal string (the domain label alone) and it should not be
// returned as a standalone error value.
func (d *Domain) Root() *Error {
	return d.root
}

// Sentinel creates a new top-level *[Error] sentinel with the given operation name
// bound to this domain. It has no underlying error (Err is nil).
func (d *Domain) Sentinel(op string) *Error {
	return &Error{Op: op, Domain: d}
}

// wrap is the internal implementation shared by Wrap, Wrapf, WrapWith, and WrapWithf.
// data may be nil; it is stored as-is in Error.Data.
func (d *Domain) wrap(op string, data any, errs ...error) error {
	var nonNilErrs []error
	for _, err := range errs {
		if err != nil {
			nonNilErrs = append(nonNilErrs, err)
		}
	}
	if len(nonNilErrs) == 0 {
		return nil
	}

	var err error
	if len(nonNilErrs) == 1 {
		err = nonNilErrs[0]
	} else {
		// errors.Join returns an error that implements Unwrap() []error
		err = errors.Join(nonNilErrs...)
	}

	return &Error{
		Op:     op,
		Err:    err,
		Data:   data,
		Domain: d,
	}
}

// Wrap aggregates one or more underlying errors using errors.Join when appropriate.
// It returns an error whose concrete type is *[Error], bound to this domain,
// so formatting uses this domain's label and formatters.
// If all provided errors are nil, Wrap returns nil (consistent with the behavior of [errors.Join]).
// An empty op string is silently omitted from the formatted output, producing "label: underlying".
func (d *Domain) Wrap(op string, errs ...error) error {
	return d.wrap(op, nil, errs...)
}

// Wrapf creates a formatted error and wraps it.
// It returns an error whose concrete type is *[Error], bound to this domain.
// This is equivalent to Wrap(op, fmt.Errorf(format, args...)).
func (d *Domain) Wrapf(op string, format string, args ...any) error {
	return d.wrap(op, nil, fmt.Errorf(format, args...))
}

// WrapWith is like [Domain.Wrap] but attaches arbitrary structured data to the error.
// data is stored in [Error.Data] and is retrievable via [errors.As]; it is not included
// in the string representation returned by [Error.Error].
//
// data may be any type. Common choices:
//   - A domain-specific context struct, for programmatic inspection by callers
//     (e.g. retry logic, circuit-breaker state, metrics dimensions).
//   - A []log/slog.Attr slice, for direct pass-through to [log/slog.LogAttrs].
//   - Any type implementing [log/slog.LogValuer], which [LogAttrs] will
//     automatically expand into slog attributes.
//
// If all provided errors are nil, WrapWith returns nil.
//
// Example - domain struct with [log/slog.LogValuer]:
//
//	type ConnCtx struct{ Host string; Attempt int }
//
//	func (c ConnCtx) LogValue() slog.Value {
//		return slog.GroupValue(
//			slog.String("host", c.Host),
//			slog.Int("attempt", c.Attempt),
//		)
//	}
//
//	return domain.WrapWith("dial", ConnCtx{host, attempt}, err)
//
//	// retrieve and log (LogAttrs walks the full chain automatically):
//	slog.LogAttrs(ctx, slog.LevelError, "dial failed",
//		append(serrors.LogAttrs(err), slog.Any("error", err))...,
//	)
//
// Example: raw slog attributes:
//
//	return domain.WrapWith("dial",
//		[]slog.Attr{slog.String("host", host), slog.Int("attempt", n)},
//		err,
//	)
func (d *Domain) WrapWith(op string, data any, errs ...error) error {
	return d.wrap(op, data, errs...)
}

// WrapWithf is like [Domain.Wrapf] but attaches arbitrary structured data to the error.
// See [Domain.WrapWith] for the semantics and conventions of data.
func (d *Domain) WrapWithf(op string, data any, format string, args ...any) error {
	return d.wrap(op, data, fmt.Errorf(format, args...))
}

// RegisterFormatFunc appends fn to the formatter chain and returns
// a cleanup function that removes the formatter when called.
// The last registered formatter to return ok=true wins (last-match semantics).
// Safe to call at any time; the returned function removes the formatter atomically.
//
// RegisterFormatFunc is safe for concurrent use, including concurrent calls to
// error formatting and other [Domain.RegisterFormatFunc] calls on this domain.
// Typically called once in an init function.
func (d *Domain) RegisterFormatFunc(fn FormatFunc) (unregister func()) {
	d.mu.Lock()
	id := d.formattersSeq
	d.formattersSeq++
	d.formatters = append(d.formatters, formatEntry{id, fn})
	d.mu.Unlock()

	return func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		for i, f := range d.formatters {
			if f.id == id {
				// shrink the slice to avoid leaks from lingering references
				d.formatters = append(d.formatters[:i], d.formatters[i+1:]...)
				return
			}
		}
	}
}

// clone returns a new Domain with the same label, delimiters, formatter, and a
// copy of the formatter chain. The new domain has an independent root sentinel.
func (d *Domain) clone() *Domain {
	d.mu.RLock()
	defer d.mu.RUnlock()
	child := &Domain{
		label:         d.label,
		delimiters:    d.delimiters,
		formatter:     d.formatter,
		formattersSeq: d.formattersSeq, // preserve
	}
	child.root = &Error{Domain: child}
	child.formatters = make([]formatEntry, len(d.formatters))
	copy(child.formatters, d.formatters)
	return child
}

// With returns a new Domain that is a copy of the receiver with the given [Option]s applied.
// The new domain has an independent root sentinel: errors from it do NOT satisfy errors.Is
// against the receiver's root. Use [Domain.Sub] when an is-a relationship is required.
//
// Calling With with no options is equivalent to a full independent copy of the domain.
//
// Common options: [WithLabel] (rename without an is-a link), [WithFormatFunc],
// [WithFormatter], [WithDelimiters], [WithLabelDelimiter], [WithPartDelimiter], [WithJoinDelimiter].
func (d *Domain) With(opts ...Option) *Domain {
	child := d.clone()
	for _, opt := range opts {
		opt(child)
	}
	return child
}

// Sub returns a new Domain for a sub-domain of d. Like [Domain.With], it applies opts to the copy,
// but additionally links the child's root to d's root, establishing an is-a relationship:
// errors.Is(err, d.Root()) returns true for any error produced by the returned domain
// or any further [Domain.Sub] domains derived from it.
//
// Sub is a one-way declaration: once linked, all existing and future errors from the
// child domain satisfy errors.Is checks against d.Root() and any of d's own ancestor
// roots (if d was itself created via Sub).
func (d *Domain) Sub(label string, opts ...Option) *Domain {
	child := d.clone()
	child.label = label
	// fresh root with a one-way link to the parent root, establishing the is-a relationship;
	// d.root is set at construction and never mutated, safe to read without holding mu
	WithBase(d)(child)
	for _, opt := range opts {
		opt(child)
	}
	return child
}

// Contains reports whether err belongs to this domain.
// It returns true when errors.Is(err, d.Root()) returns true, which includes
// errors produced by this domain directly or by any [Domain.Sub] descendant.
func (d *Domain) Contains(err error) bool {
	return errors.Is(err, d.root)
}

// RegisterTypedFormatFunc appends a type-safe formatter for errors of type T to the given
// domain's formatter chain and returns a cleanup function that removes it when called.
// The formatter fn is only called when the error is of type T; no manual type assertion needed.
// The last registered formatter to return ok=true wins (last-match semantics).
// Safe to call at any time; the returned function removes the formatter atomically.
//
// This is a standalone generic function rather than a method because Go does not support
// type parameters on methods of non-generic types.
//
// Example:
//
//	RegisterTypedFormatFunc(domain, func(e *MyError) string {
//		return fmt.Sprintf("my error: %s", e.Details)
//	})
func RegisterTypedFormatFunc[T error](d *Domain, fn func(T) string) func() {
	wrapper := func(err error) (string, bool) {
		typedErr, ok := err.(T)
		if !ok || any(typedErr) == nil /* typedErr is a typed nil */ {
			return "", false
		}

		return fn(typedErr), true
	}

	return d.RegisterFormatFunc(wrapper)
}
