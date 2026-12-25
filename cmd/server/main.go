// Package main holds the server binary entry point.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"go.uber.org/fx"

	"busypeople.tech/server/cmd/server/app"
	"busypeople.tech/server/internal/pkg/runner"
	"busypeople.tech/server/internal/pkg/sfu"
	"busypeople.tech/server/pkg/config"
)

func main() {
	defer func() {
		if r := recover(); r != nil {
			if err, ok := r.(error); ok &&
				(errors.Is(err, config.ErrParsing) || errors.Is(err, config.ErrValidation)) {
				fmt.Fprintf(os.Stderr, "Configuration error: %s\n", err.Error())
				os.Exit(1)
			}
			panic(r)
		}
	}()

	// The mode is the first argument: none for the API server, `init` for
	// the instance initialization. Their modules are in app.
	var modules []fx.Option
	run := runner.Run
	if len(os.Args) < 2 {
		modules = app.Server(embeddedSFU())
	} else {
		switch strings.ToLower(os.Args[1]) {
		case "init":
			modules = app.Init()
			run = runInit
		default:
			panic(fmt.Errorf("%s: unknown mode", os.Args[1]))
		}
	}

	code, err := run(fx.New(modules...))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error starting the server: %s\n", err.Error())
		//nolint: gocritic // Intended, this is not a config error
		os.Exit(code)
	}
	os.Exit(code)
}

// runInit runs the init mode, whose work is its start. It leaves the signals
// to their default, which kills the process: an initialization stopped halfway
// must not exit with 0, as if it were done.
func runInit(fxApp *fx.App) (int, error) {
	if err := fxApp.Start(context.Background()); err != nil {
		return 1, err
	}
	return (<-fxApp.Wait()).ExitCode, nil
}

// embeddedSFU tells whether the SFU runs in this server (SFU_EMBEDDED).
func embeddedSFU() bool {
	cfg, err := sfu.NewConfig()
	if err != nil {
		panic(err)
	}
	return cfg.Embedded
}
