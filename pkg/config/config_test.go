package config_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/pkg/config"
)

type simpleConfig struct {
	Name string `env:"NAME"`
	Port int    `env:"PORT" envDefault:"8080"`
}

type requiredConfig struct {
	Token string `env:"TOKEN,required"`
}

type validatedConfig struct {
	Level string `env:"LEVEL" envDefault:"info" validate:"oneof=debug info warn error"`
}

func TestParse_NoPrefix(t *testing.T) {
	t.Setenv("NAME", "test-app")
	t.Setenv("PORT", "3000")

	cfg, err := config.Parse[simpleConfig]()
	require.NoError(t, err)
	assert.Equal(t, "test-app", cfg.Name)
	assert.Equal(t, 3000, cfg.Port)
}

func TestParse_DefaultValues(t *testing.T) {
	cfg, err := config.Parse[simpleConfig]()
	require.NoError(t, err)
	assert.Empty(t, cfg.Name)
	assert.Equal(t, 8080, cfg.Port)
}

func TestParse_WithPrefix(t *testing.T) {
	t.Setenv("APP_NAME", "my-service")
	t.Setenv("APP_PORT", "9090")

	cfg, err := config.Parse[simpleConfig]("APP")
	require.NoError(t, err)
	assert.Equal(t, "my-service", cfg.Name)
	assert.Equal(t, 9090, cfg.Port)
}

func TestParse_PrefixIsCaseInsensitive(t *testing.T) {
	t.Setenv("APP_NAME", "from-lower")

	cfg, err := config.Parse[simpleConfig]("app")
	require.NoError(t, err)
	assert.Equal(t, "from-lower", cfg.Name)
}

func TestParse_PrefixIsTrimmed(t *testing.T) {
	t.Setenv("APP_NAME", "trimmed")

	cfg, err := config.Parse[simpleConfig](" APP ")
	require.NoError(t, err)
	assert.Equal(t, "trimmed", cfg.Name)
}

func TestParse_ErrParsing_RequiredMissing(t *testing.T) {
	_, err := config.Parse[requiredConfig]()
	require.Error(t, err)
	require.ErrorIs(t, err, config.ErrParsing)
}

func TestParse_ErrValidation(t *testing.T) {
	t.Setenv("LEVEL", "invalid")

	_, err := config.Parse[validatedConfig]()
	require.Error(t, err)
	require.ErrorIs(t, err, config.ErrValidation)
}

func TestParse_ValidationPasses(t *testing.T) {
	t.Setenv("LEVEL", "debug")

	cfg, err := config.Parse[validatedConfig]()
	require.NoError(t, err)
	assert.Equal(t, "debug", cfg.Level)
}
