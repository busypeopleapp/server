package plans_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/plans"
)

var listColumns = []string{
	"id",
	"name",
	"users",
	"storage",
	"messages",
	"projects",
	"documents",
	"created_at",
	"updated_at",
	"call_participants",
	"call_hours",
	"description",
	"external_id",
	"workspaces_count",
	"full_count",
}

func Test_Instance_List(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, m := getInstance(t)

		dbPlan := testDBPlan()
		m.read.ExpectQuery("-- name: SelectPlans").
			WithArgs(int32(10), int32(0), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows(listColumns).AddRow(
				dbPlan.ID, dbPlan.Name, dbPlan.Users, dbPlan.Storage,
				dbPlan.Messages, dbPlan.Projects, dbPlan.Documents,
				dbPlan.CreatedAt, dbPlan.UpdatedAt, dbPlan.CallParticipants, dbPlan.CallHours, db.FromString("For teams"),
				db.FromString("saas-premium"), int64(3), int64(1),
			),
			).
			Times(1)
		expectContents(m.read, testPlanID, []string{"chats"}, nil)

		got, total, err := i.List(t.Context(), plans.ListParams{
			Limit:  10,
			Offset: 0,
		})
		require.NoError(t, err)
		assert.Equal(t, int64(1), total)
		require.Len(t, got, 1)
		assert.Equal(t, "premium", got[0].Name())
		require.NotNil(t, got[0].CallParticipants())
		assert.Equal(t, int32(25), *got[0].CallParticipants())
		require.NotNil(t, got[0].CallHours())
		assert.Equal(t, int32(40), *got[0].CallHours())
		assert.Equal(t, "For teams", *got[0].Description())
		require.NotNil(t, got[0].ExternalID())
		assert.Equal(t, "saas-premium", *got[0].ExternalID())
		n, ok := got[0].Workspaces()
		assert.True(t, ok)
		assert.Equal(t, int64(3), n)
		assert.Equal(t, []plans.Feature{"chats"}, got[0].Features())
	})

	t.Run("empty result", func(t *testing.T) {
		i, m := getInstance(t)

		m.read.ExpectQuery("-- name: SelectPlans").
			WithArgs(int32(10), int32(0), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows(listColumns)).
			Times(1)

		got, total, err := i.List(t.Context(), plans.ListParams{
			Limit:  10,
			Offset: 0,
		})
		require.NoError(t, err)
		assert.Equal(t, int64(0), total)
		assert.Empty(t, got)
	})

	t.Run("database error", func(t *testing.T) {
		i, m := getInstance(t)

		m.read.ExpectQuery("-- name: SelectPlans").
			WithArgs(int32(10), int32(0), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnError(assert.AnError)

		got, total, err := i.List(t.Context(), plans.ListParams{
			Limit:  10,
			Offset: 0,
		})
		require.ErrorIs(t, err, db.ErrDB)
		assert.Equal(t, int64(0), total)
		assert.Nil(t, got)
	})
}

func Test_Instance_WorkspacesCount(t *testing.T) {
	i, m := getInstance(t)

	m.read.ExpectQuery("-- name: CountPlanWorkspaces").WithArgs(testPlanID).
		WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(4)))
	n, err := i.WorkspacesCount(t.Context(), testPlanID)
	require.NoError(t, err)
	assert.Equal(t, int64(4), n)

	m.read.ExpectQuery("-- name: CountPlanWorkspaces").WithArgs(testPlanID).WillReturnError(assert.AnError)
	_, err = i.WorkspacesCount(t.Context(), testPlanID)
	require.ErrorIs(t, err, db.ErrDB)
}
