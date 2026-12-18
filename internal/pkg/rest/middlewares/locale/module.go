// Package locale holds the locale middleware.
package locale

import (
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/log"
)

// Module is the fx module for the locale middleware.
var Module = fx.Module("middlewares/locale",
	fx.Provide(
		New,
	),
	fx.Invoke(func(*Middleware) {}),
)

// Middleware detects and applies the request locale.
type Middleware struct {
	logger *zap.Logger
}

// New creates a locale middleware from the given dependencies.
func New(logger *zap.Logger) *Middleware {
	return &Middleware{
		logger: log.ComponentLogger(logger, "middlewares", "locale"),
	}
}
