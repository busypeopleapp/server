package log_test

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/pkg/config"
)

// newLogger parses the logging configuration from the environment, mirroring
// what the module's fx provider does, then builds the logger from it.
func newLogger(t *testing.T) *zap.Logger {
	t.Helper()

	cfg, err := config.Parse[log.Config]("LOG")
	require.NoError(t, err)

	logger, err := log.New(cfg)
	require.NoError(t, err)

	return logger
}

func TestNew_DefaultConfig(t *testing.T) {
	t.Setenv("LOG_LEVEL", "") // clear any host env; envDefault:"info" applies

	logger := newLogger(t)
	require.NotNil(t, logger)
	assert.True(t, logger.Core().Enabled(zap.InfoLevel))
	assert.False(t, logger.Core().Enabled(zap.DebugLevel))
}

func TestNew_LogLevels(t *testing.T) {
	tests := []struct {
		level         string
		enabledAbove  zapcore.Level
		disabledBelow zapcore.Level
	}{
		{"debug", zap.DebugLevel, zap.DebugLevel - 1},
		{"info", zap.InfoLevel, zap.DebugLevel},
		{"warn", zap.WarnLevel, zap.InfoLevel},
		{"error", zap.ErrorLevel, zap.WarnLevel},
	}

	for _, tt := range tests {
		t.Run(tt.level, func(t *testing.T) {
			t.Setenv("LOG_LEVEL", tt.level)

			logger := newLogger(t)
			require.NotNil(t, logger)
			assert.True(t, logger.Core().Enabled(tt.enabledAbove))
			assert.False(t, logger.Core().Enabled(tt.disabledBelow))
		})
	}
}

func TestNew_ProductionConfig(t *testing.T) {
	t.Setenv("LOG_PRODUCTION", "true")

	logger := newLogger(t)
	require.NotNil(t, logger)
	assert.True(t, logger.Core().Enabled(zap.InfoLevel))
}

// zap writes to stderr by default: the logs go to stdout, whatever their
// level and the configuration.
func TestNew_WritesToStdout(t *testing.T) {
	for _, production := range []string{"false", "true"} {
		t.Run("production="+production, func(t *testing.T) {
			t.Setenv("LOG_LEVEL", "info")
			t.Setenv("LOG_PRODUCTION", production)

			stdout := capture(t, &os.Stdout)
			stderr := capture(t, &os.Stderr)
			logger := newLogger(t)
			logger.Info("all is well")
			logger.Error("all is not well")

			out := stdout()
			assert.Contains(t, out, "all is well")
			assert.Contains(t, out, "all is not well")
			assert.Empty(t, stderr())
		})
	}
}

// The invalid-level case is rejected when the configuration is parsed, which
// the module does in its fx provider rather than in New.
func TestConfig_RejectsInvalidLevel(t *testing.T) {
	t.Setenv("LOG_LEVEL", "invalid")

	_, err := config.Parse[log.Config]("LOG")
	require.ErrorIs(t, err, config.ErrValidation)
}

// capture replaces a standard output with a file until the test ends, and
// returns a function that reads what was written to it.
func capture(t *testing.T, std **os.File) func() string {
	t.Helper()

	file, err := os.CreateTemp(t.TempDir(), "std")
	require.NoError(t, err)
	original := *std
	*std = file
	t.Cleanup(func() {
		*std = original
		_ = file.Close()
	})

	return func() string {
		data, readErr := os.ReadFile(file.Name())
		require.NoError(t, readErr)
		return string(data)
	}
}
