package runner_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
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
func run(t *testing.T, onStart any, options ...fx.Option) result {
	t.Helper()
	app := fx.New(append(options, fx.NopLogger, fx.Invoke(onStart))...)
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

	t.Run("stopping runs the stop hooks, the start's context still alive", func(t *testing.T) {
		var startEnded func() error
		var errStarted error
		stops := 0
		res := run(t, func(lc fx.Lifecycle) {
			lc.Append(fx.Hook{
				OnStart: func(ctx context.Context) error {
					startEnded = ctx.Err
					time.AfterFunc(100*time.Millisecond, func() { _ = terminate() })
					return nil
				},
				OnStop: func(context.Context) error {
					stops++
					errStarted = startEnded()
					return nil
				},
			})
		})
		require.NoError(t, res.err)
		assert.Zero(t, res.code)
		assert.Equal(t, 1, stops)
		assert.NoError(t, errStarted)
	})

	t.Run("a stop that hangs ends with its timeout", func(t *testing.T) {
		release := make(chan struct{})
		defer close(release)
		res := run(t, func(lc fx.Lifecycle, shutdown fx.Shutdowner) {
			lc.Append(fx.StartStopHook(
				func() error { return shutdown.Shutdown(fx.ExitCode(3)) },
				func() { <-release },
			))
		}, fx.StopTimeout(50*time.Millisecond))
		require.ErrorIs(t, res.err, context.DeadlineExceeded)
		assert.Equal(t, 3, res.code)
	})

	t.Run("a second signal ends the stop", func(t *testing.T) {
		release := make(chan struct{})
		defer close(release)
		res := run(t, func(lc fx.Lifecycle) {
			lc.Append(fx.StartStopHook(
				func() { time.AfterFunc(100*time.Millisecond, func() { _ = terminate() }) },
				func() error {
					err := terminate()
					<-release
					return err
				},
			))
		})
		require.ErrorIs(t, res.err, runner.ErrForced)
		assert.Equal(t, 1, res.code)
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

func TestShutdownHTTP(t *testing.T) {
	t.Parallel()

	// request starts a request, and returns once it is being handled.
	request := func(t *testing.T, release <-chan struct{}) (*http.Server, <-chan error) {
		t.Helper()
		handling := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(handling)
			select {
			case <-release:
				w.WriteHeader(http.StatusOK)
			case <-r.Context().Done():
			}
		}))
		t.Cleanup(srv.Close)
		answered := make(chan error, 1)
		go func() {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, nil)
			if err != nil {
				answered <- err
				return
			}
			res, err := http.DefaultClient.Do(req)
			if err == nil {
				err = res.Body.Close()
			}
			answered <- err
		}()
		<-handling
		return srv.Config, answered
	}

	t.Run("a request in progress finishes", func(t *testing.T) {
		t.Parallel()
		release := make(chan struct{})
		srv, answered := request(t, release)
		time.AfterFunc(100*time.Millisecond, func() { close(release) })
		require.NoError(t, runner.ShutdownHTTP(t.Context(), srv, 10*time.Second))
		require.NoError(t, <-answered)
	})

	t.Run("one that takes too long is cut", func(t *testing.T) {
		t.Parallel()
		srv, answered := request(t, nil)
		err := runner.ShutdownHTTP(t.Context(), srv, 50*time.Millisecond)
		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.Error(t, <-answered)
	})
}
