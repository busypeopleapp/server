package log_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"busypeople.tech/server/internal/pkg/log"
)

func TestComponentLogger_NoComponents(t *testing.T) {
	core, _ := observer.New(zap.DebugLevel)
	logger := zap.New(core)

	result := log.ComponentLogger(logger)
	assert.Equal(t, logger, result)
}

func TestComponentLogger_SingleComponent(t *testing.T) {
	core, logs := observer.New(zap.DebugLevel)
	logger := zap.New(core)

	result := log.ComponentLogger(logger, "rest")
	require.NotNil(t, result)

	result.Info("test")
	entries := logs.All()
	require.Len(t, entries, 1)

	field, ok := findField(entries[0], log.FieldComponent)
	require.True(t, ok)
	assert.Equal(t, "rest", field.String)
}

func TestComponentLogger_MultipleComponents(t *testing.T) {
	core, logs := observer.New(zap.DebugLevel)
	logger := zap.New(core)

	result := log.ComponentLogger(logger, "rest", "handler")
	result.Info("test")

	entries := logs.All()
	require.Len(t, entries, 1)

	field, ok := findField(entries[0], log.FieldComponent)
	require.True(t, ok)
	assert.Equal(t, "rest/handler", field.String)
}

func TestComponentLogger_TrimsWhitespace(t *testing.T) {
	core, logs := observer.New(zap.DebugLevel)
	logger := zap.New(core)

	result := log.ComponentLogger(logger, " rest ", " handler ")
	result.Info("test")

	entries := logs.All()
	require.Len(t, entries, 1)

	field, ok := findField(entries[0], log.FieldComponent)
	require.True(t, ok)
	assert.Equal(t, "rest/handler", field.String)
}

func findField(entry observer.LoggedEntry, key string) (zapcore.Field, bool) {
	for _, f := range entry.Context {
		if f.Key == key {
			return f, true
		}
	}
	return zapcore.Field{}, false
}

func TestFailure(t *testing.T) {
	core, logs := observer.New(zap.DebugLevel)
	logger := zap.New(core)

	log.Failure(logger, "failed", context.Canceled)
	log.Failure(logger, "failed", fmt.Errorf("wrapped: %w", context.Canceled))
	log.Failure(logger, "failed", context.DeadlineExceeded)

	entries := logs.All()
	require.Len(t, entries, 3)
	assert.Equal(t, zapcore.DebugLevel, entries[0].Level, "a canceled request is not a fault")
	assert.Equal(t, zapcore.DebugLevel, entries[1].Level)
	assert.Equal(t, zapcore.WarnLevel, entries[2].Level, "a timeout is")
	assert.Equal(t, "context deadline exceeded", entries[2].ContextMap()["error"])
}

func TestFailureAt(t *testing.T) {
	core, logs := observer.New(zap.DebugLevel)
	logger := zap.New(core)

	log.FailureAt(logger, zapcore.InfoLevel, "failed", errors.New("boom"))
	log.FailureAt(logger, zapcore.InfoLevel, "failed", fmt.Errorf("server error: %w", context.Canceled))

	entries := logs.All()
	require.Len(t, entries, 2)
	assert.Equal(t, zapcore.InfoLevel, entries[0].Level)
	assert.Equal(t, zapcore.DebugLevel, entries[1].Level)
}
