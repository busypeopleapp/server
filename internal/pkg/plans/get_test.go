package plans_test

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/pkg/types"
)

var (
	testPlanID, _ = types.NewIDV7("a1ceab08-1e2d-7d47-a563-e68c1d685b28")

	planColumns = []string{
		"id", "name", "users", "storage", "messages", "projects", "documents",
		"created_at", "updated_at", "call_participants", "call_hours", "description", "external_id",
	}
)

func testDBPlan() *repository.Plan {
	return &repository.Plan{
		ID:               testPlanID,
		Name:             "premium",
		Users:            db.FromInt4(50),
		Storage:          db.FromInt8(1073741824),
		Messages:         db.FromInt8(10000),
		Projects:         db.FromInt4(20),
		Documents:        db.FromInt4(100),
		CallParticipants: db.FromInt4(25),
		CallHours:        db.FromInt4(40),
		CreatedAt:        time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		UpdatedAt:        time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
	}
}

func planCacheKey(id types.IDV7) string {
	return fmt.Sprintf("plan:%s", id.String())
}

// expectCacheOncePlan runs the loader of the cache and stores its result
// the way the cache would, through JSON.
func expectCacheOncePlan(t *testing.T, m *mocks, id types.IDV7) {
	t.Helper()

	m.cache.On(
		"Once",
		t.Context(),
		planCacheKey(id),
		mock.Anything,
		mock.AnythingOfType("time.Duration"),
		mock.Anything,
	).Return(nil).Run(func(args mock.Arguments) {
		fn, ok := args.Get(4).(cachestore.OnceFn)
		require.True(t, ok)
		v, err := fn(t.Context())
		require.NoError(t, err)
		raw, err := json.Marshal(v)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(raw, args.Get(2)))
	}).Once()
}

func expectCacheOncePlanError(t *testing.T, m *mocks, id types.IDV7, err error) {
	t.Helper()

	m.cache.On(
		"Once",
		t.Context(),
		planCacheKey(id),
		mock.Anything,
		mock.AnythingOfType("time.Duration"),
		mock.Anything,
	).Return(err).Once()
}

// expectContents expects the features and limits of a plan to be read.
func expectContents(conn pgxmock.PgxConnIface, id types.IDV7, features []string, limits map[string]int64) {
	fRows := pgxmock.NewRows([]string{"plan", "feature"})
	for _, f := range features {
		fRows.AddRow(id, f)
	}
	conn.ExpectQuery("-- name: SelectPlansFeatures").WithArgs([]types.IDV7{id}).WillReturnRows(fRows)
	lRows := pgxmock.NewRows([]string{"plan", "key", "value"})
	for k, v := range limits {
		lRows.AddRow(id, k, v)
	}
	conn.ExpectQuery("-- name: SelectPlansLimits").WithArgs([]types.IDV7{id}).WillReturnRows(lRows)
}

func planRow(q *repository.Plan) []any {
	return []any{
		q.ID, q.Name, q.Users, q.Storage, q.Messages, q.Projects, q.Documents,
		q.CreatedAt, q.UpdatedAt, q.CallParticipants, q.CallHours, q.Description, q.ExternalID,
	}
}

func Test_Instance_Get(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, m := getInstance(t)

		dbPlan := testDBPlan()
		m.read.ExpectQuery("-- name: SelectPlanByID").
			WithArgs(testPlanID).
			WillReturnRows(pgxmock.NewRows(planColumns).AddRow(planRow(dbPlan)...)).
			Times(1)
		expectContents(m.read, testPlanID, []string{"calendars"}, map[string]int64{"group_members": 30})

		expectCacheOncePlan(t, m, testPlanID)

		got, err := i.Get(t.Context(), testPlanID)
		require.NoError(t, err)
		assert.Equal(t, []plans.Feature{"calendars"}, got.Features())
		assert.True(t, got.Includes("calendars"))
		assert.False(t, got.Includes("chats"))
		v, ok := got.Limit("group_members")
		assert.True(t, ok)
		assert.Equal(t, int64(30), v)
		v, ok = got.Limit(plans.LimitCallParticipants)
		assert.True(t, ok)
		assert.Equal(t, int64(25), v)
		assert.Equal(t, testPlanID, got.ID())
		assert.Equal(t, "premium", got.Name())
		assert.Equal(t, int32(50), *got.Users())
		assert.Equal(t, int64(1073741824), *got.Storage())
	})

	t.Run("not found", func(t *testing.T) {
		i, m := getInstance(t)

		id := types.NewIDV7Random()
		expectCacheOncePlanError(t, m, id, db.ErrNoRows)

		got, err := i.Get(t.Context(), id)
		require.ErrorIs(t, err, plans.ErrNoSuchPlan)
		assert.Nil(t, got)
	})

	t.Run("database error", func(t *testing.T) {
		i, m := getInstance(t)

		id := types.NewIDV7Random()
		expectCacheOncePlanError(t, m, id, assert.AnError)

		got, err := i.Get(t.Context(), id)
		require.ErrorIs(t, err, db.ErrDB)
		assert.Nil(t, got)
	})
}

func Test_Instance_Get_NilLimits(t *testing.T) {
	i, m := getInstance(t)

	dbPlan := &repository.Plan{
		ID:        testPlanID,
		Name:      "unlimited",
		CreatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	m.read.ExpectQuery("-- name: SelectPlanByID").
		WithArgs(testPlanID).
		WillReturnRows(pgxmock.NewRows(planColumns).AddRow(
			dbPlan.ID, dbPlan.Name,
			pgtype.Int4{}, pgtype.Int8{}, pgtype.Int8{}, pgtype.Int4{}, pgtype.Int4{},
			dbPlan.CreatedAt, dbPlan.UpdatedAt, pgtype.Int4{}, pgtype.Int4{}, pgtype.Text{}, pgtype.Text{},
		)).
		Times(1)
	expectContents(m.read, testPlanID, nil, nil)

	expectCacheOncePlan(t, m, testPlanID)

	got, err := i.Get(t.Context(), testPlanID)
	require.NoError(t, err)
	assert.Nil(t, got.Users())
	assert.Nil(t, got.Storage())
	assert.Nil(t, got.Messages())
	assert.Nil(t, got.Projects())
	assert.Nil(t, got.Documents())
	assert.Nil(t, got.CallParticipants())
	assert.Nil(t, got.CallHours())
	assert.Empty(t, got.Features())
	_, ok := got.Limit(plans.LimitCallParticipants)
	assert.False(t, ok)
}
