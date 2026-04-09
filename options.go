package serrors

// Option configures a [Domain] at construction time or when passed to [Domain.With] or [Domain.Sub].
// Options are applied in the order they are provided.
type Option func(*Domain)

// WithLabel sets the domain label.
// It is the option counterpart of the label argument to [New], and is primarily useful in
// [Domain.With] to rename a copy without establishing an [errors.Is] link to the original:
//
//	child := parent.With(serrors.WithLabel("renamed"))
//
// An empty label is valid and suppresses the label prefix in the formatted output.
// See [New] for details.
//
// Using WithLabel in [Domain.Sub] overrides the required label argument; prefer passing the
// label directly to Sub instead.
func WithLabel(label string) Option {
	return func(d *Domain) { d.label = label }
}

// WithBase establishes an is-a link between the domain and base.
// Errors from the domain will satisfy [errors.Is] checks against base.[Domain.Root]
// and any of base's ancestor roots.
//
// This is the composable counterpart of [Domain.Sub]; use it with [New] or [Domain.With]
// when the sub-domain label is set separately or when composing multiple options:
//
//	child := serrors.New("child", serrors.WithBase(base))
//	child := serrors.New("child", serrors.WithBase(base), serrors.WithDelimiters(custom))
//
// [Domain.Sub] is a shorthand that combines a label change and WithBase internally.
//
// The base chain must be acyclic. If base already (directly or transitively) uses the
// calling domain as its own base, the resulting root chain contains a cycle and the
// behavior of [errors.Is] on any error from this domain is undefined.
func WithBase(base *Domain) Option {
	return func(d *Domain) {
		d.root = &Error{Domain: d, Err: base.root}
	}
}

// WithDelimiters sets all three delimiter strings for the domain.
// See [Delimiters] for the role of each delimiter, default values, and its interaction with [Formatter].
func WithDelimiters(d Delimiters) Option {
	return func(dom *Domain) { dom.delimiters = d }
}

// WithLabelDelimiter sets [Delimiters].Label for the domain. See [Delimiters].
func WithLabelDelimiter(delim string) Option {
	return func(d *Domain) { d.delimiters.Label = delim }
}

// WithPartDelimiter sets [Delimiters].Part for the domain.
// See [Delimiters] for the role of the part delimiter in the default top-level assembly.
func WithPartDelimiter(delim string) Option {
	return func(d *Domain) { d.delimiters.Part = delim }
}

// WithJoinDelimiter sets [Delimiters].Join for the domain.
// See [Delimiters] for the role of the join delimiter inside [errors.Join] formatting.
func WithJoinDelimiter(delim string) Option {
	return func(d *Domain) { d.delimiters.Join = delim }
}

// WithFormatFunc appends a single [FormatFunc] to the domain's formatter chain.
// It is the construction-time equivalent of [Domain.RegisterFormatFunc].
// When providing multiple formatters at construction time, list more specific or
// higher-priority formatters last so they take precedence (see [FormatFunc] for
// last-match semantics):
//
//	serrors.New("app",
//		serrors.WithFormatFunc(formatterA), // consulted first, lower priority
//		serrors.WithFormatFunc(formatterB), // consulted last, higher priority
//	)
func WithFormatFunc(fn FormatFunc) Option {
	return func(d *Domain) {
		d.formatters = append(d.formatters, formatEntry{id: d.formattersSeq, fn: fn})
		d.formattersSeq++
	}
}

// WithFormatter sets a [Formatter] on the domain. When non-nil, the formatter replaces
// the default delimiter-based assembly by receiving the leaf error and a [FormatSpec] and
// returning the final string. Use [FormatterFunc] to adapt a plain function.
//
// Example - custom layout with pipe delimiters:
//
//	domain := serrors.New(
//		"app",
//		serrors.WithDelimiters(serrors.Delimiters{Label: " | ", Part: " > ", Join: " & "}),
//		serrors.WithFormatter(serrors.FormatterFunc(
//			func(err error, spec serrors.FormatSpec) string {
//				return fmt.Sprintf("[%s] %s: %s",
//					spec.Label, strings.Join(spec.Ops, "/"), spec.Apply(err))
//			},
//		)),
//	)
func WithFormatter(f Formatter) Option {
	return func(d *Domain) { d.formatter = f }
}
