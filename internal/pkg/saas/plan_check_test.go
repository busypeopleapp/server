package saas_test

import (
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/saas"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
	wsMock "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

func Test_Instance_CheckPlan(t *testing.T) {
	// workspaceOn is a workspace in use, with a plan or none.
	workspaceOn := func(t *testing.T, plan types.NullIDV7) *wsMock.Workspace {
		t.Helper()
		w := acmeWorkspace(t, types.NewIDV7Random(), types.NullIDV7{})
		w.On("Plan").Return(plan).Maybe()
		return w
	}
	// expectUse stages what the workspace uses: 12 members, 2 KiB, 40
	// messages, 2 projects, 7 pages, 1 sign-in connection, 3 integrations.
	expectUse := func(m *mocks, ws types.IDV7) {
		m.read.ExpectQuery("-- name: SelectSaaSWorkspacesUsage").
			WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), types.NewNullIDV7FromIDV7(&ws)).
			WillReturnRows(pgxmock.NewRows([]string{
				"id", "external_id", "state", "plan_external_id",
				"seats", "storage_bytes", "messages", "projects", "documents", "call_seconds",
			}).AddRow(ws, "acme", "active", db.FromString("max"),
				int64(12), int64(2048), int64(40), int64(2), int64(7), int64(360000)))
		m.read.ExpectQuery("-- name: SelectSaaSWorkspaceFeaturesUse").WithArgs(ws).
			WillReturnRows(pgxmock.NewRows([]string{"sso_connections", "integrations"}).AddRow(int64(1), int64(3)))
	}
	target := func(row repository.Plan, features []plans.Feature, limits map[plans.LimitKey]int64) *plans.Plan {
		row.ID, row.ExternalID = types.NewIDV7Random(), db.FromString("pro")
		return plans.NewPlan(&row, features, limits)
	}

	t.Run("what exceeds the plan, and the settings it cuts", func(t *testing.T) {
		i, m := getInstance(t)
		current := managedPlan()
		w := workspaceOn(t, types.NewNullIDV7FromIDV7(new(current.ID())))
		to := target(repository.Plan{
			Users: db.FromInt4(10), Storage: db.FromInt8(1024), Messages: db.FromInt8(40),
			Projects: db.FromInt4(1), Documents: db.FromInt4(5), CallHours: db.FromInt4(1),
		}, []plans.Feature{"integrations"}, map[plans.LimitKey]int64{"integrations": 2})
		cuts := []workspacesettings.Cut{
			{Key: "calendars.sync", Before: "true", After: "false", Feature: "calendars_sync"},
		}
		m.workspaces.On("GetByExternalID", mock.Anything, "acme").Return(w, nil).Once()
		m.plans.On("GetByExternalID", mock.Anything, "pro").Return(to, nil).Once()
		m.plans.On("Get", mock.Anything, current.ID()).Return(current, nil).Once()
		expectUse(m, w.ID())
		m.wsSettings.On("Cuts", mock.Anything, w.ID(), plans.NewEntitlements(current), plans.NewEntitlements(to)).
			Return(cuts, nil).Once()

		check, err := i.CheckPlan(t.Context(), "acme", "pro")
		require.NoError(t, err)
		assert.Equal(t, []saas.Excess{
			{Kind: saas.ExcessQuota, Key: "users", Used: 12, Allowed: 10},
			{Kind: saas.ExcessQuota, Key: "storage", Used: 2048, Allowed: 1024},
			{Kind: saas.ExcessQuota, Key: "projects", Used: 2, Allowed: 1},
			{Kind: saas.ExcessQuota, Key: "documents", Used: 7, Allowed: 5},
			{Kind: saas.ExcessFeature, Key: "sso", Used: 1},
			{Kind: saas.ExcessLimit, Key: "integrations", Used: 3, Allowed: 2},
		}, check.Excesses)
		assert.Equal(t, cuts, check.Settings)
	})

	t.Run("the integrations of a plan without them", func(t *testing.T) {
		i, m := getInstance(t)
		w := workspaceOn(t, types.NullIDV7{})
		to := target(repository.Plan{}, []plans.Feature{"sso"}, nil)
		m.workspaces.On("GetByExternalID", mock.Anything, "acme").Return(w, nil).Once()
		m.plans.On("GetByExternalID", mock.Anything, "pro").Return(to, nil).Once()
		expectUse(m, w.ID())
		m.wsSettings.On("Cuts", mock.Anything, w.ID(), plans.NewEntitlements(nil), plans.NewEntitlements(to)).
			Return(nil, nil).Once()

		check, err := i.CheckPlan(t.Context(), "acme", "pro")
		require.NoError(t, err)
		assert.Equal(t, []saas.Excess{{Kind: saas.ExcessFeature, Key: "integrations", Used: 3}}, check.Excesses)
		assert.Empty(t, check.Settings)
	})

	t.Run("an unknown plan", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaces.On("GetByExternalID", mock.Anything, "acme").
			Return(workspaceOn(t, types.NullIDV7{}), nil).Once()
		m.plans.On("GetByExternalID", mock.Anything, "pro").Return(nil, plans.ErrNoSuchPlan).Once()
		_, err := i.CheckPlan(t.Context(), "acme", "pro")
		require.ErrorIs(t, err, saas.ErrUnknownPlan)
	})

	t.Run("a deleted workspace", func(t *testing.T) {
		i, m := getInstance(t)
		w := wsMock.NewWorkspace(t)
		w.On("DeletedAt").Return(new(time.Now())).Once()
		m.workspaces.On("GetByExternalID", mock.Anything, "acme").Return(w, nil).Once()
		_, err := i.CheckPlan(t.Context(), "acme", "pro")
		require.ErrorIs(t, err, workspaces.ErrNoSuchWorkspace)
	})
}
