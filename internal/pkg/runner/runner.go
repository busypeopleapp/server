// Package runner runs the servers (the API, the SFU, the TURN server) until
// they are asked to stop, including while they start. See README.md.
package runner

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.uber.org/fx"
)

// StopTimeout is how long the servers have to stop (give it to
// fx.StopTimeout): under the 10 s that Docker waits before it kills.
const StopTimeout = 8 * time.Second

// ErrForced is returned when a second signal cuts the stop short.
var ErrForced = errors.New("stopped by a second signal")

// Run starts the app, waits until it is asked to stop, by a signal (SIGINT,
// SIGTERM) or an fx.Shutdowner, stops it, and returns the code to exit with.
//
// It takes the signals before starting: fx only does when Wait is called, so
// a signal received before that would kill the process, although it may serve
// already. A signal received during the start abandons it, without an error
// and without running the stop hooks.
//
// The stop has the app's stop timeout. One that fails or takes longer is an
// error, but keeps the exit code: the app did what it was asked. A second
// signal ends it at once.
func Run(app *fx.App) (int, error) {
	stopped := app.Wait()
	if done, err := start(app); err != nil {
		return 1, err
	} else if !done {
		return 0, nil
	}
	code := (<-stopped).ExitCode

	// Only the signals received from now on: the first one was fx's.
	again := make(chan os.Signal, 1)
	signal.Notify(again, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(again)
	ctx, cancel := context.WithTimeout(context.Background(), app.StopTimeout())
	defer cancel()
	ended := make(chan error, 1)
	go func() { ended <- app.Stop(ctx) }()
	select {
	case err := <-ended:
		if err != nil {
			return code, fmt.Errorf("failed to stop: %w", err)
		}
		return code, nil
	case <-again:
		return 1, ErrForced
	}
}

// ShutdownHTTP stops an HTTP server: it takes no more requests, and those in
// progress have the given time to finish. Those left are then cut, which is
// an error, so that they do not take the time the other hooks have to stop.
func ShutdownHTTP(ctx context.Context, srv *http.Server, within time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		_ = srv.Close()
		return fmt.Errorf("requests in progress were cut: %w", err)
	}
	return nil
}

// start starts the app; false when a signal abandoned it.
func start(app *fx.App) (bool, error) {
	signaled, release := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer release()
	// The hooks may keep their context: a signal only ends it during the
	// start, so that what they started stops in its turn.
	ctx, abandon := context.WithCancel(context.Background())
	detach := context.AfterFunc(signaled, abandon)
	defer detach()
	if err := app.Start(ctx); err != nil {
		if ctx.Err() != nil && errors.Is(err, context.Canceled) {
			return false, nil
		}
		abandon()
		return false, fmt.Errorf("failed to start: %w", err)
	}
	return true, nil
}
