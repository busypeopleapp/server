package db

import (
	"context"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/health"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/pkg/config"
)

// Module is the fx module for the db.
var Module = fx.Module("db",
	fx.Provide(newConfig),
	fx.Provide(newWithHooks),
	fx.Provide(newHandler),
	health.Register(newHealthCheck),
)

// New creates a database handler from the given configuration. The connections
// themselves are opened on application start, see registerHooks.
func New(cfg Config, logger *zap.Logger) *DB {
	d := NewDB(&nop{}, &nop{})
	d.config = cfg
	d.logger = log.ComponentLogger(logger, "db")

	return d
}

// registerHooks opens the read and write connections on application start and
// closes them on stop.
func registerHooks(lc fx.Lifecycle, d *DB) {
	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			readConn, err := buildConnection(ctx, d.config.Read, false, d.logger)
			if err != nil {
				return err
			}

			writeConn, err := buildConnection(ctx, d.config.Write, true, d.logger)
			if err != nil {
				readConn.Close()
				return err
			}

			d.readConn = readConn
			d.writeConn = writeConn
			d.SetDrivers(readConn, writeConn)
			return nil
		},
		OnStop: func(_ context.Context) error {
			d.logger.Info("closing database connections")
			d.SetDrivers(&nop{}, &nop{})
			if d.readConn != nil {
				d.readConn.Close()
				d.readConn = nil
			}
			if d.writeConn != nil {
				d.writeConn.Close()
				d.writeConn = nil
			}
			return nil
		},
	})
}

// newWithHooks builds the *DB and registers its lifecycle hooks right away.
// fx runs OnStart hooks in registration order and builds a dependency before its
// dependents, so the connections are open before any dependent's OnStart.
func newWithHooks(lc fx.Lifecycle, cfg Config, logger *zap.Logger) *DB {
	d := New(cfg, logger)
	registerHooks(lc, d)
	return d
}

// newConfig parses the database configuration from the environment.
func newConfig() (Config, error) {
	return config.Parse[Config]("DB")
}

// newHandler exposes the concrete *DB under the Handler interface consumers depend on.
func newHandler(d *DB) Handler {
	return d
}
