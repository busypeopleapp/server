package runner_test

import (
	"context"
	"errors"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/fx"

	"busypeople.tech/server/internal/pkg/runner"
)

// These tests signal their own process, so they must not run in parallel:
// each would stop the apps of the others.

type result struct {
	code int
	err  error
}

// run runs an app with the hook given, and fails if it does not end.
func run(t *testing.T, onStart any) result {
	t.Helper()
	app := fx.New(fx.NopLogger, fx.Invoke(onStart))
	ended := make(chan result, 1)
	go func() {
		code, err := runner.Run(app)
		ended <- result{code: code, err: err}
	}()
	select {
	case res := <-ended:
		return res
	case <-time.After(10 * time.Second):
		require.Fail(t, "the app did not stop")
		return result{}
	}
}

func terminate() error {
	process, err := os.FindProcess(os.Getpid())
	if err != nil {
		return err
	}
	return process.Signal(syscall.SIGTERM)
}

//nolint:paralleltest // Signals its own process, see above.
func TestRun(t *testing.T) {
	t.Run("a signal during the start abandons it", func(t *testing.T) {
		res := run(t, func(lc fx.Lifecycle) {
			lc.Append(fx.StartHook(func(ctx context.Context) error {
				if err := terminate(); err != nil {
					return err
				}
				<-ctx.Done()
				return ctx.Err()
			}))
		})
		require.NoError(t, res.err)
		assert.Zero(t, res.code)
	})

	t.Run("even when what starts ignores its context", func(t *testing.T) {
		release := make(chan struct{})
		defer close(release)
		res := run(t, func(lc fx.Lifecycle) {
			lc.Append(fx.StartHook(func() error {
				err := terminate()
				<-release
				return err
			}))
		})
		require.NoError(t, res.err)
		assert.Zero(t, res.code)
	})

	t.Run("a signal once started stops it", func(t *testing.T) {
		signaled := make(chan error, 1)
		res := run(t, func(lc fx.Lifecycle) {
			lc.Append(fx.StartHook(func() {
				time.AfterFunc(100*time.Millisecond, func() { signaled <- terminate() })
			}))
		})
		require.NoError(t, <-signaled)
		require.NoError(t, res.err)
		assert.Zero(t, res.code)
	})

	t.Run("a shutdown gives its exit code", func(t *testing.T) {
		res := run(t, func(lc fx.Lifecycle, shutdown fx.Shutdowner) {
			lc.Append(fx.StartHook(func() error { return shutdown.Shutdown(fx.ExitCode(3)) }))
		})
		require.NoError(t, res.err)
		assert.Equal(t, 3, res.code)
	})

	t.Run("a failed start is an error", func(t *testing.T) {
		errStart := errors.New("no database")
		res := run(t, func(lc fx.Lifecycle) {
			lc.Append(fx.StartHook(func() error { return errStart }))
		})
		require.ErrorIs(t, res.err, errStart)
		assert.Equal(t, 1, res.code)
	})
}
