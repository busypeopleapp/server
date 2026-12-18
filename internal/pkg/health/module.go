package health

import (
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/log"
)

// Module is the fx module for the health.
var Module = fx.Module("health",
	fx.Provide(fx.Annotate(newChecker, fx.ParamTags(``, `group:"`+checksGroup+`"`))),
)

// newChecker builds the checker of the registered checks.
func newChecker(settings Settings, checks []Check, logger *zap.Logger) *Checker {
	return New(settings, checks, log.ComponentLogger(logger, "health"))
}
