package integrations_test

import (
	"errors"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_Availability(t *testing.T) {
	ws := types.NewIDV7Random()
	withoutFeature := plans.NewEntitlements(plans.NewPlan(&repository.Plan{}, nil, nil))
	withFeature := plans.NewEntitlements(
		plans.NewPlan(&repository.Plan{}, []plans.Feature{integrations.PlanFeature}, nil),
	)

	t.Run("all on", func(t *testing.T) {
		i, m := getInstance(t)
		m.settings.On("GetBool", mock.Anything, integrations.SettingsCategory, integrations.SettingsEnabled).
			Return(true, nil).Once()
		m.plans.On("Entitlements", mock.Anything, ws).Return(withFeature, nil).Once()
		m.workspaceSettings.On("Bool", mock.Anything, ws, integrations.WorkspaceEnabled).Return(true, nil).Once()
		require.NoError(t, i.Availability(t.Context(), ws))
	})

	t.Run("off on the instance, first", func(t *testing.T) {
		i, m := getInstance(t)
		m.settings.On("GetBool", mock.Anything, integrations.SettingsCategory, integrations.SettingsEnabled).
			Return(false, nil).Once()
		err := i.Availability(t.Context(), ws)
		require.ErrorIs(t, err, integrations.ErrUnavailable)
		var u *integrations.UnavailableError
		require.ErrorAs(t, err, &u)
		assert.Equal(t, integrations.StoppedByInstance, u.By)
		assert.Contains(t, err.Error(), "instance")
	})

	t.Run("not in the plan, before the workspace setting", func(t *testing.T) {
		i, m := getInstance(t)
		m.settings.On("GetBool", mock.Anything, integrations.SettingsCategory, integrations.SettingsEnabled).
			Return(true, nil).Once()
		m.plans.On("Entitlements", mock.Anything, ws).Return(withoutFeature, nil).Once()
		var u *integrations.UnavailableError
		require.ErrorAs(t, i.Availability(t.Context(), ws), &u)
		assert.Equal(t, integrations.StoppedByPlan, u.By)
	})

	t.Run("off in the workspace", func(t *testing.T) {
		i, m := getInstance(t)
		m.settings.On("GetBool", mock.Anything, integrations.SettingsCategory, integrations.SettingsEnabled).
			Return(true, nil).Once()
		m.plans.On("Entitlements", mock.Anything, ws).Return(plans.NewEntitlements(nil), nil).Once()
		m.workspaceSettings.On("Bool", mock.Anything, ws, integrations.WorkspaceEnabled).Return(false, nil).Once()
		var u *integrations.UnavailableError
		require.ErrorAs(t, i.Availability(t.Context(), ws), &u)
		assert.Equal(t, integrations.StoppedByWorkspace, u.By)
	})

	t.Run("failing to read a switch", func(t *testing.T) {
		i, m := getInstance(t)
		m.settings.On("GetBool", mock.Anything, integrations.SettingsCategory, integrations.SettingsEnabled).
			Return(true, nil).Once()
		m.plans.On("Entitlements", mock.Anything, ws).Return(plans.Entitlements{}, errors.New("boom")).Once()
		err := i.Availability(t.Context(), ws)
		require.Error(t, err)
		assert.NotErrorIs(t, err, integrations.ErrUnavailable)
	})
}

func Test_Instance_Get(t *testing.T) {
	ws := types.NewIDV7Random()

	t.Run("an integration", func(t *testing.T) {
		i, m := getInstance(t)
		r := newRow(ws, testManifest())
		pending := testManifest()
		pending.Scopes = []integrations.Scope{integrations.ScopeTasksWrite}
		r.pending = &pending
		m.read.ExpectQuery("-- name: SelectIntegration :one").WithArgs(r.id, ws).WillReturnRows(r.rows())
		in, err := i.Get(t.Context(), ws, r.id)
		require.NoError(t, err)
		assert.Equal(t, r.id, in.ID)
		assert.Equal(t, r.bot, in.Bot)
		assert.Equal(t, "notes-bot", in.Handle)
		assert.Equal(t, testManifest(), in.Manifest)
		assert.True(t, in.SetUp)
		require.NotNil(t, in.Pending)
		assert.Equal(t, pending.Scopes, in.Pending.Scopes)
		assert.Equal(t, pending.Digest(), in.PendingDigest)
		assert.Equal(t, "websocket", in.Delivery())
		assert.Empty(t, in.LogoPath())
	})

	t.Run("not found", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectIntegration :one").
			WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows(integrationColumns))
		_, err := i.Get(t.Context(), ws, types.NewIDV7Random())
		require.ErrorIs(t, err, integrations.ErrNoSuchIntegration)
	})

	t.Run("removed", func(t *testing.T) {
		i, m := getInstance(t)
		r := newRow(ws, testManifest())
		r.removedAt = time.Now()
		m.read.ExpectQuery("-- name: SelectIntegration :one").
			WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnRows(r.rows())
		_, err := i.Get(t.Context(), ws, r.id)
		require.ErrorIs(t, err, integrations.ErrNoSuchIntegration)
	})
}

func Test_Instance_Bots(t *testing.T) {
	ws := types.NewIDV7Random()

	t.Run("no bot, no query", func(t *testing.T) {
		i, _ := getInstance(t)
		out, err := i.Bots(t.Context(), ws, nil)
		require.NoError(t, err)
		assert.Empty(t, out)
	})

	t.Run("by bot", func(t *testing.T) {
		i, m := getInstance(t)
		r := newRow(ws, testManifest())
		m.read.ExpectQuery("-- name: SelectIntegrationsByBots").
			WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnRows(r.rows())
		out, err := i.Bots(t.Context(), ws, []types.IDV7{r.bot, types.NewIDV7Random()})
		require.NoError(t, err)
		require.Len(t, out, 1)
		assert.Equal(t, r.id, out[r.bot].ID)
	})
}

func Test_Instance_List(t *testing.T) {
	ws := types.NewIDV7Random()
	i, m := getInstance(t)
	a, b := newRow(ws, testManifest()), newRow(ws, testManifest())
	b.state = "setup_pending"
	rows := pgxmock.NewRows(integrationColumns)
	now := time.Now()
	for _, r := range []row{a, b} {
		rows.AddRow(r.id, r.workspace, r.bot, r.manifestURL, r.handle, r.manifest.JSON(), r.manifest.Digest(), nil,
			nil, r.state, r.secretHash, int32(1), nil, nil, nil, now, nil, nil, types.NullIDV7{}, now, nil, now)
	}
	m.read.ExpectQuery("-- name: SelectIntegrations :many").WithArgs(ws).WillReturnRows(rows)
	list, err := i.List(t.Context(), ws)
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.True(t, list[0].SetUp)
	assert.False(t, list[1].SetUp, "not active")
}
