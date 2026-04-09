// Package serrors provides structured error handling with customizable formatting and error chaining.
//
// This package supports two modes of operation:
//  1. Package-level functions that operate on a default domain
//     (suitable for applications and simple use cases).
//  2. Domain instances that allow application domains and library authors
//     to create isolated error namespaces with their own formatters.
//
// # Overview
//
// This package implements a flexible error system that supports:
//   - Structured error information with operation context
//   - Custom error formatting through formatter chains
//   - Type-safe formatter registration using Go generics
//   - Error aggregation with [errors.Join]
//   - Independent error registries for package isolation
//
// # Basic Usage
//
// Create and wrap errors using the package-level functions:
//
//	// simple error wrapping
//	err := serrors.Wrap("database.connect", dbErr)
//	// formatted error creation
//	err := serrors.Wrapf("api.request", "failed with status %d", statusCode)
//	// multiple error aggregation
//	err := serrors.Wrap("batch.process", err1, err2, err3)
//	// wrapping with structured context (see # Structured Error Context)
//	err := serrors.WrapWith("database.query", QueryCtx{UserID: id, Table: "orders"}, dbErr)
//
// # Error Formatting
//
// Errors are formatted compactly in a single line:
//
//	"error: operation: <underlying error>"
//
// When multiple errors are joined, they are separated by semicolons:
//
//	"error: operation: <first error>; <second error>; <third error>"
//
// # Custom Formatters
//
// Register custom formatters for specific error types:
//
//	// normal approach
//	serrors.RegisterFormatFunc(func(err error) (string, bool) {
//	    myErr, ok := err.(*MyError)
//	    if !ok || myErr == nil {
//	        return "", false
//	    }
//	    return fmt.Sprintf("code=%d: %s", myErr.Code, myErr.Message), true
//	})
//
//	// type-safe approach with generics (explicit domain required)
//	serrors.RegisterTypedFormatFunc(serrors.Default(), func(myErr *MyError) string {
//	    return fmt.Sprintf("code=%d: %s", myErr.Code, myErr.Message)
//	})
//
// Formatters are consulted in reverse registration order; the last formatter
// to return ok=true wins (last-match semantics). If no formatter matches,
// the error's Error() method is used as a fallback.
//
// # Domain Isolation
//
// Create independent domains for package isolation:
//
//	domain := serrors.New("my-package")
//	domain.RegisterFormatFunc(myFormatFunc)
//
//	// errors bound to this domain use its label and formatters
//	err := domain.Wrap("operation", underlyingErr)
//
// This prevents formatting conflicts when multiple packages use this library.
//
// # Error Inspection
//
// Use standard library error inspection functions or the package-level helpers:
//
//	// check error type
//	var myErr *MyError
//	if errors.As(err, &myErr) {
//	    // handle MyError
//	}
//	// check for sentinel errors
//	if errors.Is(err, serrors.Default().Root()) {
//	    // error originated from this package
//	}
//	// extract *Error and inspect Op in one call
//	if e, ok := serrors.AsError(err); ok {
//	    fmt.Println("Op:", e.Op)
//	}
//	// first non-nil Data of the given type in the chain
//	ctx, ok := serrors.AnyDataAs[ConnCtx](err)
//
// # Package-Level Functions
//
// These functions operate on the default domain:
//
//	Default() *Domain // return the current default domain
//	SetDefault(d *Domain) // replace the default domain
//	Reset() // replace the default domain with a fresh stock domain; useful in tests
//	Sentinel(op string) *Error // create a sentinel on the default domain
//	RegisterFormatFunc(fn FormatFunc) func() // register formatter; call returned func to unregister
//	Wrap(op string, errs ...error) error // wrap errors
//	Wrapf(op string, format string, args ...any) error // wrap formatted error
//	WrapWith(op string, data any, errs ...error) error // wrap with structured context
//	WrapWithf(op string, data any, format string, args ...any) error // wrap formatted error with context
//
// # Sentinel Hierarchies
//
// Build a typed error hierarchy without [fmt.Errorf]:
//
//	var ErrParent = domain.Sentinel("parent") // *Error, no parent
//	var ErrChild = ErrParent.Derive("child") // *Error, child of ErrParent
//	return ErrChild.Detail("closed") // plain literal message
//	return ErrChild.Detailf("closed after %d retries", n) // formatted message
//
//	errors.Is(ErrChild, ErrParent) // true
//	errors.Is(ErrChild, domain.Root()) // true
//
// [Error.Derive] returns a *[Error] and supports [errors.As] inspection on Op.
// [Error.Detail] and [Error.Detailf] return a plain error wrapping e with a message suffix.
//
// Note that using [fmt.Errorf] is totally fine and compatible with this package,
// but the Derive/Detail/Detailf methods provide a more concise way to build error
// hierarchies without needing to define custom error types or use [fmt.Errorf] directly.
//
// # Domain Methods
//
// These methods operate on specific domains:
//
//	d.Label() string
//	d.Root() *Error
//	d.Sentinel(op string) *Error
//	d.Wrap(op string, errs ...error) error
//	d.Wrapf(op string, format string, args ...any) error
//	d.WrapWith(op string, data any, errs ...error) error
//	d.WrapWithf(op string, data any, format string, args ...any) error
//	d.RegisterFormatFunc(fn FormatFunc) func() // use RegisterTypedFormatFunc[T] for type-safe registration
//	d.With(opts ...Option) *Domain // independent copy; passing no options is equivalent to a full clone
//	d.Sub(label string, opts ...Option) *Domain // new domain, linked root (is-a link)
//	d.Contains(err error) bool // report whether err belongs to this domain
//
// # Error Methods
//
// These methods are available on *Error values:
//
//	e.Derive(op string) *Error // typed child sentinel, same domain
//	e.Detail(msg string) error // plain leaf with literal message
//	e.Detailf(format string, args ...any) error // plain leaf with formatted message
//	e.LogValue() slog.Value // implements slog.LogValuer; plain string or group with [MessageKey]
//
// # Standalone Functions
//
// These functions work with any domain or error value:
//
//	RegisterTypedFormatFunc[T error](d *Domain, fn func(T) string) func()
//	Walk(err error, fn func(*Error) bool) // walk the chain, call fn for each *Error node; return false to stop
//	AsError(err error) (*Error, bool) // extract the first *Error from the chain
//	AnyDataAs[T any](err error) (T, bool) // first Data in the chain assignable to T
//	AllDataAs[T any](err error) []T // all Data values in the chain assignable to T, outermost first
//	LogAttrs(err error) []log/slog.Attr // walk chain, collect Data as slog attrs
//	CaptureStackTrace() StackTrace // capture call stack, up to [DefaultStackDepth] frames
//	CaptureStackTraceN(depth, skip int) StackTrace // capture at most depth frames, skip extra wrapper frames
//	DefaultFormatter() Formatter // return the built-in Formatter; useful as a base for wrapping the default output
//	FormatError(d *Domain, err error) string // format err as if produced by d; useful in tests
//
// Note: [RegisterTypedFormatFunc] is a standalone generic function rather than
// a method due to Go's limitation of type parameters on methods of non-generic types.
//
// # Structured Error Context
//
// [d.WrapWith] and [d.WrapWithf] attach arbitrary structured data to a
// runtime error via the Data field of *[Error]. This data is excluded from the
// string returned by [Error.Error] and is intended for programmatic use:
// logging, metrics, retry logic, circuit-breaker state, etc ...
//
// [Error.Data] may be any type. Recommended choices:
//
//	// 1. Domain struct: statically typed, direct field access, programmatic
//	type ConnCtx struct{ Host string; Attempt int }
//
//	return domain.WrapWith("dial", ConnCtx{host, attempt}, err)
//
//	// 2. Domain struct implementing log/slog.LogValuer: automatic slog expansion
//	func (c ConnCtx) LogValue() slog.Value {
//	    return slog.GroupValue(slog.String("host", c.Host), slog.Int("attempt", c.Attempt))
//	}
//
//	// 3. []log/slog.Attr: quick inline attrs, direct slog pass-through
//	return domain.WrapWith("dial",
//	    []slog.Attr{slog.String("host", host), slog.Int("attempt", n)},
//	    err,
//	)
//
// Retrieve context with [errors.As] and [LogAttrs] (if data implements [slog.LogValuer]):
//
//	var e *serrors.Error
//	if errors.As(err, &e) {
//	    // programmatic: direct type assertion on a single node
//	    if ctx, ok := e.Data.(ConnCtx); ok && ctx.Attempt >= maxRetries {
//	        return ErrGiveUp
//	    }
//	}
//	// structured logging: LogAttrs walks the full chain, handles []slog.Attr,
//	// slog.LogValuer, and arbitrary types (wrapped as slog.Any("data", ...))
//	slog.LogAttrs(ctx, slog.LevelError, "dial failed",
//	    append(serrors.LogAttrs(err), slog.Any("error", err))...,
//	)
//
// To collect Data from all layers of a wrapped error chain:
//
//	for _, ctx := range serrors.AllDataAs[ConnCtx](err) {
//	    // ctx is the typed Data value from each matching *Error node, outermost first
//	}
//
// # Stack Traces
//
// Stack traces are supported as an opt-in mechanism via the [StackTrace] type and
// [CaptureStackTrace] helper. There is no domain-level flag; the caller captures a
// trace only where it is explicitly needed, by passing [CaptureStackTrace] as the data
// argument to [Domain.WrapWith] or [Domain.WrapWithf]:
//
//	err := domain.WrapWith("op", serrors.CaptureStackTrace(), cause)
//
// Retrieval uses the existing inspection API, no special functions are needed:
//
//	stacks := serrors.AllDataAs[serrors.StackTrace](err)
//	for _, st := range stacks {
//	    for _, f := range st.Frames() {
//	        fmt.Printf("%s:%d %s\n", f.File, f.Line, f.Function)
//	    }
//	}
//
// Because [StackTrace] implements [log/slog.LogValuer], it is automatically expanded
// by [LogAttrs] and [Error.LogValue] when stored as [Error.Data]. All resolved frames
// are joined into a single semicolon-separated string emitted under the key
// [StackTraceKey] ("stack"), so the output is human-readable and searchable:
//
//	slog.Error("request failed", "err", wrappedErr)
//	// -> err.message="service: op: cause" err.stack="github.com/user/app/file.go:13 main.initApp; github.com/user/app/main.go:17 main.run"
//
// See [StackTrace] for pitfalls (Data field conflict, skip depth, frame resolution)
// and their mitigations.
//
// # Concurrency Safety
//
// All [Domain] operations are safe for concurrent use. See [Domain.RegisterFormatFunc]
// and [Domain.Wrap] for per-method guidance.
//
// # Error Chaining
//
// Every *[Error] compares equal to the root sentinel of its domain via [errors.Is].
// Use Default().Root() to match any error from the current default domain:
//
//	if errors.Is(err, serrors.Default().Root()) {
//	    // err originated from the default domain
//	}
//
// For a custom domain, use its own root:
//
//	domain := serrors.New("my-lib")
//	ErrMyLib := domain.Root()
//	// errors.Is(err, ErrMyLib) is true for any *Error from domain
package serrors
