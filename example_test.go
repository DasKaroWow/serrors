package serrors_test

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/MarwanAlsoltany/serrors"
)

// httpError is a custom error type used to demonstrate RegisterTypedFormatFunc.
type httpError struct {
	Code int
	Text string
}

func (e *httpError) Error() string {
	return fmt.Sprintf("%d %s", e.Code, e.Text)
}

// ExampleNew demonstrates creating a domain and wrapping a basic error.
func ExampleNew() {
	d := serrors.New("my-app")
	err := d.Wrap("database connect", errors.New("connection refused"))
	fmt.Println(err)

	// Output:
	// my-app: database connect: connection refused
}

// ExampleDomain_Sentinel demonstrates building a sentinel error hierarchy and
// verifying that errors.Is matches any ancestor in the tree.
func ExampleDomain_Sentinel() {
	d := serrors.New("my-app")

	ErrNetwork := d.Sentinel("network")
	ErrNetworkDial := ErrNetwork.Derive("dial")
	ErrNetworkTLS := ErrNetwork.Derive("tls handshake")

	fmt.Println(ErrNetwork)
	fmt.Println(ErrNetworkDial)
	fmt.Println(errors.Is(ErrNetworkDial, ErrNetwork))
	fmt.Println(errors.Is(ErrNetworkTLS, ErrNetwork))
	fmt.Println(errors.Is(ErrNetworkDial, ErrNetworkTLS))

	// Output:
	// my-app: network
	// my-app: network: dial
	// true
	// true
	// false
}

// ExampleDomain_Wrap_multiple demonstrates wrapping multiple errors in a single call.
// The result is a compact single-line message delimited by semicolons.
func ExampleDomain_Wrap_multiple() {
	d := serrors.New("my-app")
	err := d.Wrap("batch",
		errors.New("item 1: invalid"),
		errors.New("item 3: timeout"),
	)
	fmt.Println(err)

	// Output:
	// my-app: batch: item 1: invalid; item 3: timeout
}

// ExampleDomain_WrapWith demonstrates attaching structured data to an error.
// The data is excluded from the error string but accessible via errors.As.
func ExampleDomain_WrapWith() {
	type ConnCtx struct {
		Host    string
		Attempt int
	}

	d := serrors.New("my-app")
	err := d.WrapWith("dial", ConnCtx{"db-primary", 3}, errors.New("connection refused"))

	// Data is intentionally excluded from the error string.
	fmt.Println(err)

	// Retrieve the structured context programmatically.
	var e *serrors.Error
	if errors.As(err, &e) {
		ctx := e.Data.(ConnCtx)
		fmt.Printf("host=%s attempt=%d\n", ctx.Host, ctx.Attempt)
	}

	// Output:
	// my-app: dial: connection refused
	// host=db-primary attempt=3
}

// ExampleError_Detail demonstrates attaching a literal message to a sentinel
// as a plain leaf error. The result participates in errors.Is but is not *Error.
func ExampleError_Detail() {
	d := serrors.New("my-app")
	ErrService := d.Sentinel("service")

	err := ErrService.Detail("upstream unavailable")
	fmt.Println(err)
	fmt.Println(errors.Is(err, ErrService))

	// Output:
	// my-app: service: upstream unavailable
	// true
}

// ExampleError_Detailf demonstrates attaching a formatted message to a sentinel.
// %w is supported, so any wrapped error remains reachable via errors.Is.
func ExampleError_Detailf() {
	d := serrors.New("my-app")
	ErrNetwork := d.Sentinel("network")
	cause := errors.New("i/o timeout")

	err := ErrNetwork.Detailf("dial %q: %w", "db:5432", cause)
	fmt.Println(err)
	fmt.Println(errors.Is(err, ErrNetwork))
	fmt.Println(errors.Is(err, cause))

	// Output:
	// my-app: network: dial "db:5432": i/o timeout
	// true
	// true
}

// ExampleRegisterTypedFormatFunc demonstrates a type-safe format function for a
// concrete third-party error type. The nil check and type assertion are handled
// automatically by the generic wrapper.
func ExampleRegisterTypedFormatFunc() {
	d := serrors.New("my-app")
	unregister := serrors.RegisterTypedFormatFunc(d, func(e *httpError) string {
		return fmt.Sprintf("HTTP %d (%s)", e.Code, e.Text)
	})
	defer unregister()

	err := d.Wrap("request", &httpError{404, "Not Found"})
	fmt.Println(err)

	// Output:
	// my-app: request: HTTP 404 (Not Found)
}

// ExampleDomain_Sub demonstrates creating a sub-domain with an is-a link to its
// parent. Errors from the child satisfy errors.Is against the parent's root.
func ExampleDomain_Sub() {
	platform := serrors.New("platform")
	payments := platform.Sub("payments")

	err := payments.Wrap("charge", errors.New("card declined"))
	fmt.Println(err)
	fmt.Println(errors.Is(err, payments.Root()))
	fmt.Println(errors.Is(err, platform.Root())) // true via Sub link

	// Output:
	// payments: charge: card declined
	// true
	// true
}

// ExampleDelimiters demonstrates replacing the default ": " delimiters.
func ExampleDelimiters() {
	d := serrors.New("service",
		serrors.WithDelimiters(serrors.Delimiters{
			Label: " | ",
			Part:  " -> ",
			Join:  " & ",
		}),
	)
	err := d.Wrap("handler", errors.New("request failed"))
	fmt.Println(err)

	// Output:
	// service | handler -> request failed
}

// ExampleFormatterFunc demonstrates a full-control Formatter that replaces the
// default delimiter-based assembly with a custom layout.
func ExampleFormatterFunc() {
	d := serrors.New("my-app",
		serrors.WithFormatter(serrors.FormatterFunc(
			func(err error, spec serrors.FormatSpec) string {
				path := strings.Join(spec.Ops, "/")
				if path == "" {
					return fmt.Sprintf("[%s] %s", spec.Label, spec.Apply(err))
				}
				return fmt.Sprintf("[%s/%s] %s", spec.Label, path, spec.Apply(err))
			},
		)),
	)
	err := d.Wrap("handler", errors.New("request timeout"))
	fmt.Println(err)

	// Output:
	// [my-app/handler] request timeout
}

// ExampleWalk demonstrates walking every *Error node in an error chain,
// from outermost to innermost.
func ExampleWalk() {
	d := serrors.New("my-app")
	ErrStore := d.Sentinel("store")
	ErrQuery := ErrStore.Derive("query")

	err := d.Wrap("handler", ErrQuery)
	serrors.Walk(err, func(e *serrors.Error) bool {
		fmt.Printf("op=%q\n", e.Op)
		return true
	})

	// Output:
	// op="handler"
	// op="query"
	// op="store"
}

// ExampleAsError demonstrates extracting the first *Error from a chain without
// declaring a temporary variable.
func ExampleAsError() {
	d := serrors.New("my-app")
	err := d.Wrap("read file", errors.New("no such file"))

	e, ok := serrors.AsError(err)
	fmt.Println(ok)
	fmt.Println(e.Op)

	// Output:
	// true
	// read file
}

// ExampleAnyDataAs demonstrates retrieving the first typed Data value found
// anywhere in the error chain.
func ExampleAnyDataAs() {
	d := serrors.New("my-app")
	err := d.WrapWith("op", "request-id=abc123", errors.New("not found"))

	id, ok := serrors.AnyDataAs[string](err)
	fmt.Println(ok)
	fmt.Println(id)

	// Output:
	// true
	// request-id=abc123
}

// ExampleAllDataAs demonstrates collecting typed Data from every *Error node in
// the chain, ordered outermost to innermost.
func ExampleAllDataAs() {
	d := serrors.New("my-app")
	inner := d.WrapWith("connect", "host=db-primary", errors.New("timeout"))
	outer := d.WrapWith("retry", "attempt=2", inner)

	for _, s := range serrors.AllDataAs[string](outer) {
		fmt.Println(s)
	}

	// Output:
	// attempt=2
	// host=db-primary
}

// ExampleCaptureStackTrace demonstrates attaching an opt-in stack trace to an
// error. The trace is stored as Error.Data and retrieved via AllDataAs.
func ExampleCaptureStackTrace() {
	d := serrors.New("my-app")
	err := d.WrapWith("op", serrors.CaptureStackTrace(), errors.New("something failed"))

	stacks := serrors.AllDataAs[serrors.StackTrace](err)
	if len(stacks) > 0 {
		frames := stacks[0].Frames()
		// the first frame is always the direct call site
		fmt.Println(len(frames) > 0)
		fmt.Println(frames[0].Function != "")
	}

	// Output:
	// true
	// true
}

// ExampleError_LogValue demonstrates that *Error implements slog.LogValuer.
// Without Data it returns a plain string value; with Data it returns a slog group.
func ExampleError_LogValue() {
	d := serrors.New("my-app")

	// no Data: LogValue returns a plain string value
	e1, _ := serrors.AsError(d.Wrap("op", errors.New("fail")))
	fmt.Println(e1.LogValue().Kind())

	// with Data: LogValue returns a slog group (message + data attributes)
	e2, _ := serrors.AsError(d.WrapWith("op",
		[]slog.Attr{slog.String("host", "db")},
		errors.New("fail"),
	))
	fmt.Println(e2.LogValue().Kind())

	// Output:
	// String
	// Group
}

// ExampleLogAttrs demonstrates collecting slog attributes from every *Error node
// in the chain, outermost first. Nodes without Data are silently skipped.
func ExampleLogAttrs() {
	d := serrors.New("my-app")
	inner := d.WrapWith("connect",
		[]slog.Attr{slog.String("host", "db"), slog.Int("attempt", 1)},
		errors.New("timeout"),
	)
	outer := d.Wrap("request", inner)

	for _, attr := range serrors.LogAttrs(outer) {
		fmt.Printf("%s=%v\n", attr.Key, attr.Value)
	}

	// Output:
	// host=db
	// attempt=1
}
