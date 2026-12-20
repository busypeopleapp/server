package realtime_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func TestModule_DisabledWithoutCacheStore(t *testing.T) {
	dbDriver, _, _ := testhelpers.GetTestDB(t)
	var rt *realtime.Instance
	app := fxtest.New(t,
		fx.Provide(
			// Disabled, realtime touches neither the broker nor workspaces.
			func() *broker.Instance { return nil },
			func() *workspaces.Instance { return nil },
			func() db.Handler { return dbDriver },
			// A cache store that never connected: disabled.
			func() *cachestore.Store { return cachestore.NewStore(nil, "", zap.NewNop()) },
			zap.NewNop,
		),
		realtime.Module,
		fx.Populate(&rt),
	)
	app.RequireStart()
	t.Cleanup(app.RequireStop)

	user, ws := types.NewIDV7Random(), types.NewIDV7Random()
	_, _, err := rt.CreateTicket(t.Context(), user, types.NewIDV7Random(), false)
	require.ErrorIs(t, err, realtime.ErrDisabled)
	_, err = rt.ConsumeTicket(t.Context(), "any")
	require.ErrorIs(t, err, realtime.ErrDisabled)
	_, _, err = rt.CreateIntegrationTicket(t.Context(), realtime.IntegrationTicket{})
	require.ErrorIs(t, err, realtime.ErrDisabled)
	require.ErrorIs(t, rt.ServeIntegration(t.Context(), nil, realtime.IntegrationTicket{}, nil), realtime.ErrDisabled)
	require.ErrorIs(t, rt.SetStatus(t.Context(), user, realtime.StatusAway), realtime.ErrDisabled)

	presence, err := rt.GetPresence(t.Context(), []types.IDV7{user})
	require.NoError(t, err)
	require.Len(t, presence, 1)
	assert.Equal(t, realtime.StatusOffline, presence[0].Status)

	require.NoError(t, rt.Relay(t.Context(), ws, []types.IDV7{user}, realtime.Frame{Type: "typing"}))
	assert.False(t, rt.HasWorkspace(ws))
	rt.Sweep(t.Context())
}
