// Package log handles logging.
package log

import (
	"fmt"
	"strings"

	"go.uber.org/fx"
	"go.uber.org/fx/fxevent"
	"go.uber.org/zap"

	"busypeople.tech/server/pkg/config"
)

// Module is the fx module for the log.
var Module = fx.Module("log",
	fx.Provide(newConfig),
	fx.Provide(New),
	fx.WithLogger(func(log *zap.Logger) fxevent.Logger {
		return &ZapLogger{Logger: log}
	}),
)

// New creates and configures a new zap logger from the given configuration.
func New(cfg Config) (*zap.Logger, error) {
	var zapCfg zap.Config

	if cfg.Production {
		zapCfg = zap.NewProductionConfig()
	} else {
		zapCfg = zap.NewDevelopmentConfig()
	}
	// zap's default is stderr. The logs are the program's output: whatever
	// runs it collects them from there. zap's own failures stay on stderr.
	zapCfg.OutputPaths = []string{"stdout"}

	switch strings.ToLower(cfg.Level) {
	case "debug":
		zapCfg.Level = zap.NewAtomicLevelAt(zap.DebugLevel)
	case "info":
		zapCfg.Level = zap.NewAtomicLevelAt(zap.InfoLevel)
	case "warn":
		zapCfg.Level = zap.NewAtomicLevelAt(zap.WarnLevel)
	case "error":
		zapCfg.Level = zap.NewAtomicLevelAt(zap.ErrorLevel)
	}

	logger, err := zapCfg.Build(zap.WrapCore(CanceledCore))
	if err != nil {
		return nil, fmt.Errorf("failed to create logger: %w", err)
	}

	logger.Debug("Starting logger")

	return logger, nil
}

// newConfig parses the logging configuration from the environment.
func newConfig() (Config, error) {
	return config.Parse[Config]("LOG")
}
