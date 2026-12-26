package app_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/fx"

	"busypeople.tech/server/cmd/server/app"
	"busypeople.tech/server/internal/pkg/broker"
)

// TestModes checks that the dependency graph of each mode builds: every
// constructor finds its dependencies, without running any of them.
func TestModes(t *testing.T) {
	t.Parallel()

	modes := map[string][]fx.Option{
		"server":              app.Server(false),
		"server with the SFU": app.Server(true),
		"init":                app.Init(),
	}
	for name, modules := range modes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.NoError(t, fx.ValidateApp(modules...))
		})
	}
}

// TestInit_OutboxOnly checks that init leaves the broker's messages to the
// server: it lacks some of its handlers (the first member of the first
// workspace missed its default channel).
func TestInit_OutboxOnly(t *testing.T) {
	t.Setenv("SETTINGS_KEY", "MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE=")

	var cfg broker.Config
	require.NoError(t, fx.New(append(app.Init(), fx.Populate(&cfg))...).Err())
	require.True(t, cfg.OutboxOnly)
}
