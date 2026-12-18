// Package i18n provides internationalization functionalities.
package i18n

import (
	"context"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
)

// Module is the fx module for the i18n.
var Module = fx.Module("i18n",
	fx.Provide(New),
	fx.Invoke(registerHooks),
)

// I is the i18n module instance.
type I struct {
	db     db.Handler
	logger *zap.Logger
}

// New creates the i18n module instance.
func New(db db.Handler, logger *zap.Logger) *I {
	return &I{
		db:     db,
		logger: logger.With(zap.String("component", "i18n")),
	}
}

// registerHooks loads the translations on application start.
func registerHooks(lc fx.Lifecycle, i *I) {
	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			return i.load(ctx)
		},
	})
}
