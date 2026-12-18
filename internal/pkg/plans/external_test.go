package plans_test

import (
	"testing"

	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/plans"
)

func Test_Instance_GetByExternalID(t *testing.T) {
	t.Run("returns it with its contents", func(t *testing.T) {
		i, m := getInstance(t)
		dbPlan := testDBPlan()
		dbPlan.ExternalID = db.FromString("pro")
		m.read.ExpectQuery("-- name: SelectPlanByExternalID").
			WithArgs("pro").
			WillReturnRows(pgxmock.NewRows(planColumns).AddRow(planRow(dbPlan)...))
		expectContents(m.read, testPlanID, []string{"calendars"}, map[string]int64{"group_members": 30})

		got, err := i.GetByExternalID(t.Context(), "pro")
		require.NoError(t, err)
		assert.Equal(t, testPlanID, got.ID())
		assert.Equal(t, new("pro"), got.ExternalID())
		assert.Equal(t, []plans.Feature{"calendars"}, got.Features())
	})

	t.Run("unknown", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectPlanByExternalID").
			WithArgs("pro").
			WillReturnRows(pgxmock.NewRows(planColumns))

		_, err := i.GetByExternalID(t.Context(), "pro")
		require.ErrorIs(t, err, plans.ErrNoSuchPlan)
	})

	t.Run("db error", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectPlanByExternalID").
			WithArgs("pro").
			WillReturnError(assert.AnError)

		_, err := i.GetByExternalID(t.Context(), "pro")
		require.ErrorIs(t, err, db.ErrDB)
	})
}

func Test_Instance_Create_usedExternalID(t *testing.T) {
	i, m := getInstance(t)
	m.write.ExpectBegin()
	m.write.ExpectQuery("-- name: InsertPlan").
		WithArgs("pro", pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), db.FromString("pro")).
		WillReturnError(&pgconn.PgError{Code: pgerrcode.UniqueViolation, ConstraintName: "plans_external_id_index"})
	m.write.ExpectRollback()

	got, err := i.Create(t.Context(), plans.CreateParams{Name: "pro", ExternalID: new("pro")})
	require.ErrorIs(t, err, plans.ErrUsedExternalID)
	assert.Nil(t, got)
}
