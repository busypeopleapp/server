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

func TestCanceledCore(t *testing.T) {
	canceled := fmt.Errorf("failed to list reminders: %w", context.Canceled)

	t.Run("a canceled error is logged at debug level, without stack", func(t *testing.T) {
		core, logs := observer.New(zap.DebugLevel)
		logger := zap.New(log.CanceledCore(core), zap.AddStacktrace(zap.WarnLevel))

		logger.Warn("failed to list reminders", zap.Error(canceled))
		logger.Error("failed again", zap.Error(canceled))

		entries := logs.AllUntimed()
		require.Len(t, entries, 2)
		for _, e := range entries {
			assert.Equal(t, zapcore.DebugLevel, e.Level)
			assert.Empty(t, e.Stack)
		}
	})

	t.Run("it is dropped when debug is off", func(t *testing.T) {
		core, logs := observer.New(zap.InfoLevel)
		logger := zap.New(log.CanceledCore(core))

		logger.Warn("failed to list reminders", zap.Error(canceled))
		assert.Zero(t, logs.Len())
	})

	t.Run("a canceled error added with With counts too", func(t *testing.T) {
		core, logs := observer.New(zap.DebugLevel)
		logger := zap.New(log.CanceledCore(core)).With(zap.Error(canceled))

		logger.Warn("failed")
		require.Equal(t, 1, logs.Len())
		assert.Equal(t, zapcore.DebugLevel, logs.All()[0].Level)
	})

	t.Run("other errors and timeouts keep their level", func(t *testing.T) {
		core, logs := observer.New(zap.InfoLevel)
		logger := zap.New(log.CanceledCore(core))

		logger.Warn("failed", zap.Error(errors.New("database error")))
		logger.Warn("too slow", zap.Error(fmt.Errorf("query: %w", context.DeadlineExceeded)))
		logger.Info("no error")

		entries := logs.AllUntimed()
		require.Len(t, entries, 3)
		assert.Equal(t, zapcore.WarnLevel, entries[0].Level)
		assert.Equal(t, zapcore.WarnLevel, entries[1].Level)
		assert.Equal(t, zapcore.InfoLevel, entries[2].Level)
	})
}
