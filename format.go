package serrors

import (
	"strings"
)

const (
	defaultLabelDelimiter = ": "
	defaultPartDelimiter  = ": "
	defaultJoinDelimiter  = "; "
)

// Delimiters controls the three delimiter strings used when formatting errors produced by a [Domain].
// To customize individual fields, use a struct literal or the dedicated With*Delimiter options:
//
//	delims := serrors.Delimiters{Label: ": ", Part: ": ", Join: "; "} // start from defaults
//	delims.Join = " & " // override just one
//	domain := serrors.New("app", serrors.WithDelimiters(delims))
//
//	// or set a single field without a struct literal:
//	domain := serrors.New("app", serrors.WithPartDelimiter(" > "))
type Delimiters struct {
	// Label separates the domain label from the first op or tail. Default: ": ".
	Label string
	// Part separates individual ops from each other and from the tail. Default: ": ".
	Part string
	// Join separates individual child errors of an [errors.Join] aggregate. Default: "; ".
	Join string
}

// defaultDelimiters returns a [Delimiters] value with all fields set to their defaults
func defaultDelimiters() Delimiters {
	return Delimiters{
		Label: defaultLabelDelimiter,
		Part:  defaultPartDelimiter,
		Join:  defaultJoinDelimiter,
	}
}

// FormatFunc formats an error to a compact string representation.
// Return ("", false) if this formatter does not handle the given error type.
//
// The formatter chain uses last-match semantics: the last registered [FormatFunc]
// to return ok=true wins. A catch-all formatter (one that returns true for every error),
// silently shadows ALL previously registered formatters for that domain. Register catch-all
// formatters first (lowest priority) and narrow, type-specific ones last (highest priority).
type FormatFunc func(error) (s string, ok bool)

// formatEntry is an entry in the domain's formatter chain.
// id is a monotone sequence number assigned at registration time,
// used as a stable identity for deregistration. It is never reused.
type formatEntry struct {
	id uint
	fn FormatFunc
}

// noopFormatFunc is a [FormatFunc] that always returns ("", false).
// Useful in testing as a placeholder when no formatting is needed.
func noopFormatFunc(_ error) (string, bool) {
	return "", false
}

// FormatSpec carries the formatting pipeline for a domain snapshot.
// It is passed to [Formatter.Format] alongside the leaf error, so the formatter
// can produce any desired string representation without being constrained by
// pre-assembled pieces.
//
// FormatSpec is pure data, it holds no hidden state. Use [FormatSpec.Apply]
// to format any error through the domain's [FormatFunc] chain.
type FormatSpec struct {
	// Label is the domain label (e.g. "error", "my-app"). An empty label omits the label prefix.
	Label string
	// Ops is the operation chain, ancestor-first (outermost to innermost). May be empty.
	Ops []string
	// Delimiters contains the domain's configured delimiter strings.
	Delimiters Delimiters
	// formatters is the domain's [FormatFunc] chain snapshot. It is unexported because
	// iterating it directly requires reimplementing last-match semantics, nil-pointer
	// guarding for typed nils, and the err.Error() fallback; all of which [FormatSpec.Apply]
	// already handles. Use Apply; this field exists only for internal construction.
	formatters []FormatFunc
}

// Apply formats err through the domain's [FormatFunc] chain using last-match semantics,
// applying the spec's label and delimiters, and falling back to err.Error() when no
// registered formatter matches.
//
// Use this inside a [Formatter.Format] implementation to format any error,
// both the primary leaf and any children of an [errors.Join] aggregate:
//
//	return fmt.Sprintf("[%s] %s: %s", spec.Label, strings.Join(spec.Ops, "/"), spec.Apply(err))
func (spec FormatSpec) Apply(err error) string {
	return format(err, spec.Label, spec.Delimiters, spec.formatters)
}

// Formatter is the full-control interface for assembling an error's string representation.
// It receives the leaf error and a [FormatSpec] holding the domain's label, ops, delimiters,
// and [FormatFunc] chain. Set on a [Domain] via [WithFormatter].
//
// Use [DefaultFormatter] when only wrapping or post-processing the default output is needed
// (rather than replacing the entire assembly), to avoid reimplementing the full assembly logic
// and ensure consistent application of [Delimiters] and [FormatFunc]s.
//
// Use [FormatterFunc] to implement Formatter with a plain function.
type Formatter interface {
	Format(err error, spec FormatSpec) string
}

// FormatterFunc is a function type that implements [Formatter].
// It allows using a plain function wherever a [Formatter] is expected.
//
// Example:
//
//	domain := serrors.New("app",
//		serrors.WithFormatter(serrors.FormatterFunc(
//			func(err error, spec serrors.FormatSpec) string {
//				return fmt.Sprintf("[%s] %s: %s",
//					spec.Label,
//					strings.Join(spec.Ops, "/"),
//					spec.Apply(err))
//			},
//		)),
//	)
type FormatterFunc func(err error, spec FormatSpec) string

// Format implements [Formatter].
func (f FormatterFunc) Format(err error, spec FormatSpec) string {
	return f(err, spec)
}

// DefaultFormatter returns the built-in [Formatter] implementation.
// It applies the [FormatFunc] chain, uses [Delimiters.Join] for [errors.Join] aggregates,
// and assembles the final string as:
//
//	label + Delimiters.Label + ops[0] + Delimiters.Part + ... + Delimiters.Part + tail
//
// DefaultFormatter is useful as a base when you want to wrap the default output:
//
//	formatter := serrors.DefaultFormatter()
//	domain := serrors.New("app",
//		serrors.WithFormatter(serrors.FormatterFunc(
//			func(err error, spec serrors.FormatSpec) string {
//				return "[" + formatter.Format(err, spec) + "]"
//			},
//		)),
//	)
func DefaultFormatter() Formatter {
	return defaultFormatter{}
}

type defaultFormatter struct{}

var _ Formatter = (*defaultFormatter)(nil)

func (defaultFormatter) Format(err error, spec FormatSpec) string {
	rest := make([]string, 0, len(spec.Ops)+1)
	rest = append(rest, spec.Ops...)

	if err != nil {
		if tail := spec.Apply(err); tail != "" {
			rest = append(rest, tail)
		}
	}

	if len(rest) == 0 {
		return spec.Label
	}

	if spec.Label == "" {
		return strings.Join(rest, spec.Delimiters.Part)
	}

	result := spec.Label
	result += spec.Delimiters.Label
	result += strings.Join(rest, spec.Delimiters.Part)

	return result
}

// formatConfig is a consistent, immutable copy of the formatting-relevant
// fields of a [Domain], captured under a single RLock via [Domain.snapshot].
type formatConfig struct {
	label      string
	delimiters Delimiters
	formatter  Formatter
	formatters []FormatFunc
}

// formatError owns the full formatting flow for an *[Error].
// It walks the *Error chain to collect ops and the leaf error,
// builds a [FormatSpec] from the domain snapshot, and dispatches to the formatter.
// cfg.formatter is nil when the domain uses the built-in [DefaultFormatter].
func formatError(e *Error, cfg formatConfig) string {
	// walk the *Error chain collecting Op values; prepend so deepest ancestor
	// ends up first (ancestor-first order) without a separate reversal pass
	var ops []string
	var err error // leaf error

	current := e
	for {
		if current.Op != "" {
			ops = append([]string{current.Op}, ops...)
		}
		if current.Err == nil {
			break
		}
		if next, ok := current.Err.(*Error); ok {
			current = next
		} else {
			err = current.Err
			break
		}
	}

	spec := FormatSpec{
		Label:      cfg.label,
		Ops:        ops,
		Delimiters: cfg.delimiters,
		formatters: cfg.formatters,
	}

	if cfg.formatter != nil {
		return cfg.formatter.Format(err, spec)
	}

	return DefaultFormatter().Format(err, spec)
}

// format recursively formats err into a compact single-line string.
// label is the label of the enclosing Error (used to strip redundant label prefixes).
// formatters is a snapshot of the formatter chain.
func format(
	err error,
	label string,
	delimiters Delimiters,
	formatters []FormatFunc,
) string {
	// this case should already be filtered out earlier
	// it is added as a safeguard in case any custom error type
	// implements interface { Unwrap() []error } and returns nil
	if err == nil {
		return "<nil>"
	}

	// if underlying is an *[Error], delegate to its own [Error.Error]() method and strip
	// the label prefix to avoid "<label>: <label>: op: ..." redundancy in nested contexts
	prefix := label + delimiters.Label
	if nestedErr, ok := err.(*Error); ok {
		errStr := nestedErr.Error()
		if strings.HasPrefix(errStr, prefix) {
			return errStr[len(prefix):]
		}
		return errStr
	}

	// if underlying implements interface{ Unwrap() []error }
	// (e.g. errors.Join result), format children compactly (no newlines)
	if joinedErr, ok := err.(interface{ Unwrap() []error }); ok {
		ancestors := joinedErr.Unwrap()
		parts := make([]string, 0, len(ancestors))
		for _, err := range ancestors {
			parts = append(parts, format(err, label, delimiters, formatters))
		}
		return strings.Join(parts, delimiters.Join)
	}

	// consult registered formatters in reverse order (last-match wins)
	for i := len(formatters) - 1; i >= 0; i-- {
		if errStr, ok := formatters[i](err); ok {
			return errStr
		}
	}

	return err.Error()
}

// FormatError formats err as if it were produced by d, applying d's label, [FormatFunc]
// chain, and [Formatter]. It is useful for validating custom formatter configurations
// in tests without constructing errors through the normal API.
func FormatError(d *Domain, err error) string {
	return (&Error{Err: err, Domain: d}).Error()
}
