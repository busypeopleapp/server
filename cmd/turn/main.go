// Command turn is the STUN/TURN server of calls: it lets call devices find
// their public address, and relays their media through NATs and firewalls,
// accepting the short-lived credentials the API derives
// (chats.TURNCredentials, the TURN REST scheme). See README.md.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"go.uber.org/fx"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/metrics/exporter"
	"busypeople.tech/server/internal/pkg/metrics/exportersettings"
	"busypeople.tech/server/internal/pkg/settings"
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
		adminlogs.Module,
		broker.Module,
		// The settings events tell when calls.turn_secret or the metrics
		// settings change.
		broker.ReceiveOnly(broker.ChannelSettings),
		cachestore.Module,
		db.Module,
		log.Module,
		log.Server(log.ServerTURN),
		settings.Module,
		turn.Module,
		exportersettings.Module(exporter.RoleTURN),
	)
	if err := app.Start(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "Error starting the TURN server: %s\n", err.Error())
		//nolint: gocritic // Intended, this is not a config error
		os.Exit(1)
	}
	sig := <-app.Wait()
	os.Exit(sig.ExitCode)
}
