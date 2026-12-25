// Package runner runs the servers (the API, the SFU, the TURN server) until
// they are asked to stop, including while they start. See README.md.
package runner

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"syscall"

	"go.uber.org/fx"
)

// Run starts the app, waits until it is asked to stop, by a signal (SIGINT,
// SIGTERM) or an fx.Shutdowner, and returns the code to exit with.
//
// It takes the signals before starting: fx only does when Wait is called, so
// a signal received before that would kill the process, although it may serve
// already. A signal received during the start abandons it, without an error.
func Run(app *fx.App) (int, error) {
	stopped := app.Wait()
	// Apart from fx's signals, which do not end the start. The hooks get this
	// context, so it must not end once they are done, only with the app.
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := app.Start(ctx); err != nil {
		if ctx.Err() != nil && errors.Is(err, context.Canceled) {
			return 0, nil
		}
		return 1, err
	}
	return (<-stopped).ExitCode, nil
}
