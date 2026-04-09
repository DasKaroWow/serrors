package serrors

import (
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
)

// StackTrace holds raw program counters captured at a call site via [CaptureStackTrace].
//
// # Design rationale
//
// Stack traces are supported as a plain Data value rather than a dedicated field on
// *[Error] or a domain-level option. This was a deliberate choice with three goals:
//
//  1. Zero overhead when not used. [CaptureStackTrace] is only called when the consumer
//     explicitly passes it to [Domain.WrapWith] or [Domain.WrapWithf]. Domains and
//     errors that do not use stack traces incur no allocation or runtime cost.
//
//  2. Consistency with the existing API. Stack traces use the same [Error.Data]
//     channel as any other structured context. They are collected by [AllDataAs],
//     formatted by [LogAttrs], and expanded by [log/slog.LogValuer],
//     no new inspection functions are needed.
//
//  3. Library isolation. A domain that uses stack traces does not affect any other
//     domain. The caller controls exactly which wrap site captures a stack.
//
// # Pitfall: Data conflict
//
// [Error.Data] is a single field. Attaching a [StackTrace] to a [Domain.WrapWith]
// call occupies the entire Data slot, preventing a domain-specific context struct
// from being attached at the same node.
//
// Mitigation - embed [StackTrace] in the context struct:
//
//	type ConnCtx struct {
//		Host    string
//		Attempt int
//		Stack   serrors.StackTrace // embed here
//	}
//
//	func (c ConnCtx) LogValue() slog.Value {
//		// expand all fields including stack for automatic slog output
//	}
//
//	return domain.WrapWith("dial", ConnCtx{host, attempt, serrors.CaptureStackTrace()}, err)
//
// Alternatively, add a second wrapping layer dedicated to the trace (not recommended):
//
//	inner := domain.WrapWith("dial", ConnCtx{host, attempt}, err)
//	return domain.WrapWith("dial.trace", serrors.CaptureStackTrace(), inner)
//
// # Pitfall: frame counts and skip depth
//
// [runtime.Callers] captures frames starting from the call site. The skip argument
// used internally removes [runtime.Callers] and the capture function itself from the
// output, so the first frame is the direct caller of [CaptureStackTrace] or
// [CaptureStackTraceN]. If the call site is inside a helper function, use
// [CaptureStackTraceN] with a non-zero skip argument instead,
// passing 1 for each wrapper layer, or inline the call instead.
//
// # Pitfall: frame resolution and module paths
//
// [StackTrace] stores raw program counters ([]uintptr). These are resolved to
// human-readable [runtime.Frame] values lazily in [StackTrace.Frames] and
// [StackTrace.LogValue]. [StackTrace.Frames] returns raw [runtime.Frame] values with
// absolute file paths from the build environment. [StackTrace.LogValue] trims known
// build-environment prefixes: module cache path, main module import path, Go source tree
// (if contains "/go/src/") from file paths, yielding module-qualified or package-relative
// paths where possible; on binaries and unknown paths where no trimming rule applies,
// the original absolute path is preserved.

// DefaultStackDepth is the maximum number of frames captured by [CaptureStackTrace].
// Pass it to [CaptureStackTraceN] to match the default behavior:
//
//	serrors.CaptureStackTrace() // default 32 frames
//	serrors.CaptureStackTraceN(serrors.DefaultStackDepth, 0) // identical
const DefaultStackDepth = 32

// StackTrace holds raw program counters captured at a call site.
// Use [CaptureStackTrace] to obtain a value and [StackTrace.Frames] to resolve
// the counters to human-readable [runtime.Frame] values.
//
// StackTrace implements [log/slog.LogValuer] so that when it is stored as
// [Error.Data] it is automatically expanded by [LogAttrs] and [Error.LogValue]
// into a single slog string attribute keyed by [StackTraceKey] ("stack"), with
// all resolved frames semicolon-separated in "file:line function" format:
//
//	slog.Error("request failed", "err", wrappedErr)
//	// -> err.message="service: op: cause" err.stack="github.com/user/myapp/store.go:42 main.openDB; github.com/user/myapp/main.go:17 main.run"
//
// Retrieve from an error chain with [AllDataAs]:
//
//	stacks := serrors.AllDataAs[serrors.StackTrace](err)
//	for _, st := range stacks {
//		for _, f := range st.Frames() {
//			fmt.Printf("%s:%d %s\n", f.File, f.Line, f.Function)
//		}
//	}
type StackTrace []uintptr

// Frames resolves the raw program counters in st to [runtime.Frame] values.
// Returns nil if st is empty.
// Frames are ordered from outermost caller (index 0) to innermost (runtime internals).
func (st StackTrace) Frames() []runtime.Frame {
	if len(st) == 0 {
		return nil
	}
	iter := runtime.CallersFrames([]uintptr(st))
	var frames []runtime.Frame
	for {
		f, more := iter.Next()
		frames = append(frames, f)
		if !more {
			break
		}
	}
	return frames
}

// captureStackTrace is the shared implementation for [CaptureStackTrace] and [CaptureStackTraceN].
// [CaptureStackTrace] passes skip=3, removing runtime.Callers, captureStackTrace, and
// CaptureStackTrace itself, so the first frame is always its direct caller.
// [CaptureStackTraceN] passes skip=3+(extra)skip, additionally skipping any requested wrapper layers.
func captureStackTrace(depth, skip int) StackTrace {
	buf := make([]uintptr, depth)
	count := runtime.Callers(skip, buf)
	return StackTrace(buf[:count])
}

// CaptureStackTrace captures the current goroutine's call stack and returns it as a
// [StackTrace], collecting up to [DefaultStackDepth] frames. The first frame is the
// direct caller of CaptureStackTrace.
//
// Use [CaptureStackTraceN] when you need a specific frame limit or skip control.
//
// CaptureStackTrace is intended to be called as a Data argument to [Domain.WrapWith] or
// [Domain.WrapWithf] at the precise call site where context should be captured:
//
//	err := domain.WrapWith("op", serrors.CaptureStackTrace(), cause)
//
// See [StackTrace] for retrieval and slog integration details.
func CaptureStackTrace() StackTrace {
	return captureStackTrace(DefaultStackDepth, 3)
}

// CaptureStackTraceN is like [CaptureStackTrace] but gives explicit control over
// both the frame limit and additional wrapper frames to skip.
// depth must be greater than zero; passing zero or a negative value panics.
// skip is the number of additional frames to skip above CaptureStackTraceN's
// direct caller; must be >= 0, panics otherwise. Use skip when CaptureStackTraceN
// is called from inside a helper function, pass 1 for each wrapper layer between
// the call site and CaptureStackTraceN:
//
//	func wrapWithTrace(op string, err error) error {
//		return domain.WrapWith(op,
//			serrors.CaptureStackTraceN(serrors.DefaultStackDepth, 1),
//			err)
//	}
func CaptureStackTraceN(depth, skip int) StackTrace {
	if depth <= 0 {
		panic("serrors: CaptureStackTraceN: depth must be greater than zero")
	}
	if skip < 0 {
		panic("serrors: CaptureStackTraceN: skip must be >= 0")
	}
	return captureStackTrace(depth, 3+skip)
}

// mainModulePath returns the main module's import path (e.g. "github.com/user/app"),
// or "" if build info is unavailable.
var mainModulePath = sync.OnceValue(func() string {
	var path string
	if info, ok := debug.ReadBuildInfo(); ok {
		path = info.Main.Path
	}
	return path
})

// trimBuildPath shortens an absolute frame file path by stripping known
// build-environment prefixes. mod is the main module's import path (see [moduleMainPath]);
// passing "" skips the main-module check.
//
// Trimming rules, applied in order:
//   - Module cache paths (containing /pkg/mod/) -> strip up to and including /pkg/mod/.
//   - Main module paths -> strip up to mod (only when mod appears in the path).
//   - Standard library paths (containing /go/src/) -> strip up to and including /go/src/.
//   - All other paths are returned unchanged.
func trimBuildPath(path, module string) string {
	if _, after, ok := strings.Cut(path, "/pkg/mod/"); ok {
		return after
	}
	if module != "" {
		if i := strings.Index(path, module); i >= 0 {
			return path[i:]
		}
	}
	// runtime.GOROOT() is not used here due to its pitfalls, see its deprecation notice
	if _, after, ok := strings.Cut(path, "/go/src/"); ok {
		return after
	}
	return path
}

// trimPath shortens an absolute frame file path for display in [StackTrace.LogValue].
// See [trimBuildPath] for the full trimming rules.
func trimPath(path string) string {
	return trimBuildPath(path, mainModulePath())
}
