package log

import (
	"context"
	"errors"
	"slices"
	"strings"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

var (
	// FieldComponent holds the field name holding the component that emits log.
	FieldComponent = "component"
)

// Failure logs a failure as a warning, or at debug level when the request
// was canceled (the client left, or the server stops): not a fault to
// look into. `err` is added to `fields`.
func Failure(logger *zap.Logger, msg string, err error, fields ...zap.Field) {
	FailureAt(logger, zapcore.WarnLevel, msg, err, fields...)
}

// FailureAt logs a failure at `level`, or at debug level when the request
// was canceled, like [Failure].
func FailureAt(logger *zap.Logger, level zapcore.Level, msg string, err error, fields ...zap.Field) {
	fields = append(fields, zap.Error(err))
	if errors.Is(err, context.Canceled) {
		level = zapcore.DebugLevel
	}
	logger.Log(level, msg, fields...)
}

// ComponentLogger returns a logger with a "component" field set to
// the given components trimmed and joined by "/".
// If no components are provided, the original logger is returned unchanged.
//
// Examples:
//
//	ComponentLogger(logger)                        // returns logger as-is
//	ComponentLogger(logger, "rest")                // component: "rest"
//	ComponentLogger(logger, "rest", "handler")     // component: "rest/handler"
//	ComponentLogger(logger, " rest ", " handler ") // component: "rest/handler"
func ComponentLogger(logger *zap.Logger, components ...string) *zap.Logger {
	if len(components) == 0 {
		return logger
	}

	trimmed := slices.Collect(func(yield func(string) bool) {
		for _, c := range components {
			if !yield(strings.TrimSpace(c)) {
				return
			}
		}
	})

	return logger.With(zap.String(FieldComponent, strings.Join(trimmed, "/")))
}
