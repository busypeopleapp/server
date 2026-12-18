package app_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/fx"

	"busypeople.tech/server/cmd/server/app"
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
