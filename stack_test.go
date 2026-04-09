package serrors

import (
	"errors"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCaptureStackTrace(t *testing.T) {
	testFunc := t.Name()

	t.Run("ReturnsNonEmptySlice", func(t *testing.T) {
		st := CaptureStackTrace()
		assert.NotEmpty(t, st)
	})

	t.Run("FirstFrameIsDirectCaller", func(t *testing.T) {
		st := CaptureStackTrace()
		frames := st.Frames()
		assert.NotEmpty(t, frames)
		// the first resolved frame must contain this test's function name
		assert.Contains(t, frames[0].Function, testFunc)
	})

	t.Run("DepthBoundedByDefaultConst", func(t *testing.T) {
		st := CaptureStackTrace()
		assert.LessOrEqual(t, len(st), DefaultStackDepth)
	})
}

func TestCaptureStackTraceN(t *testing.T) {
	testFunc := t.Name()

	t.Run("RespectsDepthLimit", func(t *testing.T) {
		st := CaptureStackTraceN(3, 0)
		assert.LessOrEqual(t, len(st), 3)
	})

	t.Run("FirstFrameIsDirectCaller", func(t *testing.T) {
		st := CaptureStackTraceN(DefaultStackDepth, 0)
		frames := st.Frames()
		assert.NotEmpty(t, frames)
		assert.Contains(t, frames[0].Function, testFunc)
	})

	t.Run("PanicsOnZeroDepth", func(t *testing.T) {
		assert.Panics(t, func() { CaptureStackTraceN(0, 0) })
	})

	t.Run("PanicsOnNegativeDepth", func(t *testing.T) {
		assert.Panics(t, func() { CaptureStackTraceN(-1, 0) })
	})

	t.Run("PanicsOnNegativeSkip", func(t *testing.T) {
		assert.Panics(t, func() { CaptureStackTraceN(DefaultStackDepth, -1) })
	})

	t.Run("WithDefaultConstMatchesCaptureStackTrace", func(t *testing.T) {
		a := CaptureStackTrace()
		b := CaptureStackTraceN(DefaultStackDepth, 0)
		// same goroutine, same call-stack depth -> same number of captured frames
		assert.Equal(t, len(a), len(b))
	})

	t.Run("SkipsOneWrapperLayer", func(t *testing.T) {
		// helper simulates a wrapper function; extraSkip=1 removes helper from the top.
		helper := func() StackTrace {
			return CaptureStackTraceN(DefaultStackDepth, 1)
		}
		frames := helper().Frames()
		assert.NotEmpty(t, frames)
		// the first frame must be this closure's caller, not helper itself.
		assert.Contains(t, frames[0].Function, testFunc)
	})
}

func TestStackTraceFrames(t *testing.T) {
	t.Run("EmptyReturnsNil", func(t *testing.T) {
		var st StackTrace
		assert.Nil(t, st.Frames())
	})

	t.Run("ReturnsResolvedFrames", func(t *testing.T) {
		st := CaptureStackTrace()
		frames := st.Frames()
		assert.NotEmpty(t, frames)
		for _, f := range frames {
			// every resolved frame must have a non-empty function name
			assert.NotEmpty(t, f.Function)
		}
	})

	t.Run("FrameCountMatchesCapture", func(t *testing.T) {
		st := CaptureStackTrace()
		frames := st.Frames()
		// runtime.CallersFrames may synthesize an extra epilogue entry; allow plus/minus 1
		assert.InDelta(t, len(st), len(frames), 1)
	})
}

func TestStackTraceRoundTripViaData(t *testing.T) {
	t.Run("StoredAndRetrievedViaAllDataAs", func(t *testing.T) {
		d := New("service")
		err := d.WrapWith("op", CaptureStackTrace(), errors.New("cause"))

		stacks := AllDataAs[StackTrace](err)
		assert.Len(t, stacks, 1)
		assert.NotEmpty(t, stacks[0].Frames())
	})

	t.Run("MultipleLayersCollectedOuterToInner", func(t *testing.T) {
		d := New("service")
		inner := d.WrapWith("inner", CaptureStackTrace(), errors.New("cause"))
		outer := d.WrapWith("outer", CaptureStackTrace(), inner)

		stacks := AllDataAs[StackTrace](outer)
		assert.Len(t, stacks, 2)
		// both must have resolvable frames
		assert.NotEmpty(t, stacks[0].Frames())
		assert.NotEmpty(t, stacks[1].Frames())
	})

	t.Run("MixedLayersOnlyStackTraceNodesCollected", func(t *testing.T) {
		d := New("service")
		type ConnCtx struct{ Host string }
		inner := d.WrapWith("inner", ConnCtx{"db"}, errors.New("cause"))
		outer := d.WrapWith("outer", CaptureStackTrace(), inner)

		stacks := AllDataAs[StackTrace](outer)
		// only outer node has StackTrace Data; inner has ConnCtx
		assert.Len(t, stacks, 1)
	})

	t.Run("NilErrorReturnedWhenAllNil", func(t *testing.T) {
		d := New("service")
		err := d.WrapWith("op", CaptureStackTrace(), nil)
		assert.Nil(t, err)
	})
}

func TestStackTraceFrameContent(t *testing.T) {
	t.Run("FramesHaveFileAndLine", func(t *testing.T) {
		st := CaptureStackTrace()
		frames := st.Frames()
		assert.NotEmpty(t, frames)
		// top frame (direct caller) must have a non-zero line number and non-empty file
		assert.NotEmpty(t, frames[0].File)
		assert.Greater(t, frames[0].Line, 0)
	})

	t.Run("FramesTypeIsRuntimeFrame", func(t *testing.T) {
		st := CaptureStackTrace()
		frames := st.Frames()
		assert.IsType(t, runtime.Frame{}, frames[0])
	})
}

func TestTrimBuildPath(t *testing.T) {
	t.Run("ModuleCachePathStripped", func(t *testing.T) {
		got := trimBuildPath(
			"/home/user/go/pkg/mod/github.com/foo/bar@v0.0.0/file.go",
			"github.com/user/app",
		)
		assert.Equal(t, "github.com/foo/bar@v0.0.0/file.go", got)
	})

	t.Run("MainModulePathStripped", func(t *testing.T) {
		got := trimBuildPath(
			"/build/prefix/github.com/user/app/package/file.go",
			"github.com/user/app",
		)
		assert.Equal(t, "github.com/user/app/package/file.go", got)
	})

	t.Run("StdlibPathStripped", func(t *testing.T) {
		got := trimBuildPath(
			"/usr/local/go/src/net/http/server.go",
			"github.com/user/app",
		)
		assert.Equal(t, "net/http/server.go", got)
	})

	t.Run("UnrecognizedPathUnchanged", func(t *testing.T) {
		got := trimBuildPath(
			"/some/custom/file.go",
			"",
		)
		assert.Equal(t, "/some/custom/file.go", got)
	})
}
