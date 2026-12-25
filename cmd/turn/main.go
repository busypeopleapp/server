// Command turn is the STUN/TURN server of calls: it lets call devices find
// their public address, and relays their media through NATs and firewalls,
// accepting the short-lived credentials the API derives (the TURN REST
// scheme). It needs only the API's address and the key of its call node: the
// API sends it its configuration. See README.md.
package main

import (
	"errors"
	"fmt"
	"os"

	"go.uber.org/fx"

	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/metrics/exporter"
	"busypeople.tech/server/internal/pkg/runner"
	"busypeople.tech/server/internal/pkg/turn"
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

	app := fx.New(
		fx.NopLogger,
		fx.StopTimeout(runner.StopTimeout),
		log.Module,
		log.Server(log.ServerTURN),
		turn.Module,
		exporter.Module(exporter.RoleTURN),
	)
	code, err := runner.Run(app)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error running the TURN server: %s\n", err.Error())
		//nolint: gocritic // Intended, this is not a config error
		os.Exit(code)
	}
	os.Exit(code)
}
