package plans_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/pkg/types"
)

func Test_Entitlements(t *testing.T) {
	t.Run("no plan includes everything and limits nothing", func(t *testing.T) {
		e := plans.NewEntitlements(nil)
		assert.Nil(t, e.Plan())
		assert.True(t, e.Includes(testFeature))
		_, ok := e.Limit(testLimit)
		assert.False(t, ok)
	})

	t.Run("a plan includes its features and sets its limits", func(t *testing.T) {
		e := plans.NewEntitlements(plans.NewPlan(testDBPlan(), []plans.Feature{testFeature},
			map[plans.LimitKey]int64{testLimit: 4}))
		assert.True(t, e.Includes(testFeature))
		assert.False(t, e.Includes("other"))
		v, ok := e.Limit(testLimit)
		assert.True(t, ok)
		assert.Equal(t, int64(4), v)
		v, ok = e.Limit(plans.LimitCallParticipants)
		assert.True(t, ok)
		assert.Equal(t, int64(25), v)
	})
}

// expectCacheOnceWorkspacePlan runs the loader of the workspace plan cache.
func expectCacheOnceWorkspacePlan(t *testing.T, m *mocks, ws types.IDV7) {
	t.Helper()
	m.cache.On("Once", t.Context(), "workspace_plan:"+ws.String(), mock.Anything,
		mock.AnythingOfType("time.Duration"), mock.Anything).
		Return(nil).Run(func(args mock.Arguments) {
		fn, ok := args.Get(4).(cachestore.OnceFn)
		require.True(t, ok)
		v, err := fn(t.Context())
		require.NoError(t, err)
		raw, err := json.Marshal(v)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(raw, args.Get(2)))
	}).Once()
}

func Test_Instance_Entitlements(t *testing.T) {
	ws := types.NewIDV7Random()

	t.Run("a workspace without a plan has everything", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectWorkspacePlan").WithArgs(ws).WillReturnError(db.ErrNoRows)
		expectCacheOnceWorkspacePlan(t, m, ws)

		e, err := i.Entitlements(t.Context(), ws)
		require.NoError(t, err)
		assert.Nil(t, e.Plan())
	})

	t.Run("a workspace reads its plan", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectWorkspacePlan").WithArgs(ws).
			WillReturnRows(pgxmock.NewRows([]string{"workspace", "plan", "set_on"}).
				AddRow(ws, types.NewNullIDV7FromIDV7(&testPlanID), time.Now()))
		expectCacheOnceWorkspacePlan(t, m, ws)
		m.read.ExpectQuery("-- name: SelectPlanByID").WithArgs(testPlanID).
			WillReturnRows(pgxmock.NewRows(planColumns).AddRow(planRow(testDBPlan())...))
		expectContents(m.read, testPlanID, []string{string(testFeature)}, nil)
		expectCacheOncePlan(t, m, testPlanID)

		e, err := i.Entitlements(t.Context(), ws)
		require.NoError(t, err)
		require.NotNil(t, e.Plan())
		assert.True(t, e.Includes(testFeature))
		assert.False(t, e.Includes("other"))
	})

	t.Run("a deleted plan is like no plan", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectWorkspacePlan").WithArgs(ws).
			WillReturnRows(pgxmock.NewRows([]string{"workspace", "plan", "set_on"}).
				AddRow(ws, types.NewNullIDV7FromIDV7(&testPlanID), time.Now()))
		expectCacheOnceWorkspacePlan(t, m, ws)
		expectCacheOncePlanError(t, m, testPlanID, db.ErrNoRows)

		e, err := i.Entitlements(t.Context(), ws)
		require.NoError(t, err)
		assert.Nil(t, e.Plan())
	})

	t.Run("forgetting a workspace drops its cached plan", func(t *testing.T) {
		i, m := getInstance(t)
		m.cache.On("Delete", t.Context(), "workspace_plan:"+ws.String()).Return(nil).Once()
		i.ForgetWorkspace(t.Context(), ws)
	})
}

func Test_Entitlements_Snapshot(t *testing.T) {
	t.Run("no plan", func(t *testing.T) {
		s := plans.NewEntitlements(nil).Snapshot()
		assert.False(t, s.Planned)
		assert.Nil(t, plans.EntitlementsFromSnapshot(s).Plan())
	})

	t.Run("a plan round-trips, call participants included", func(t *testing.T) {
		e := plans.NewEntitlements(plans.NewPlan(testDBPlan(), []plans.Feature{testFeature},
			map[plans.LimitKey]int64{testLimit: 4}))
		s := e.Snapshot()
		assert.True(t, s.Planned)
		assert.Equal(t, map[string]int64{string(testLimit): 4, string(plans.LimitCallParticipants): 25}, s.Limits)

		back := plans.EntitlementsFromSnapshot(s)
		assert.True(t, back.Includes(testFeature))
		assert.False(t, back.Includes("other"))
		v, ok := back.Limit(testLimit)
		assert.True(t, ok)
		assert.Equal(t, int64(4), v)
		v, ok = back.Limit(plans.LimitCallParticipants)
		assert.True(t, ok)
		assert.Equal(t, int64(25), v)
	})
}
