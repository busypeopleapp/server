package plans_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_Create(t *testing.T) {
	t.Run("happy path with all limits", func(t *testing.T) {
		i, m := getInstance(t)

		dbPlan := testDBPlan()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertPlan").
			WithArgs("premium", db.FromInt4(50), db.FromInt8(1073741824), db.FromInt8(10000), db.FromInt4(20), db.FromInt4(100), db.FromInt4(25), db.FromInt4(40), db.FromString("For teams"), pgtype.Text{}).
			WillReturnRows(pgxmock.NewRows(planColumns).AddRow(planRow(dbPlan)...)).
			Times(1)
		m.write.ExpectExec("-- name: ReplacePlanFeatures").
			WithArgs(testPlanID, []string{string(testFeature)}).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectExec("-- name: UpsertPlanLimit").
			WithArgs(testPlanID, string(testLimit), int64(7)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		expectContents(m.write, testPlanID, []string{string(testFeature)}, map[string]int64{string(testLimit): 7})
		m.write.ExpectCommit()

		got, err := i.Create(t.Context(), plans.CreateParams{
			Name:             "premium",
			Users:            new(int32(50)),
			Storage:          new(int64(1073741824)),
			Messages:         new(int64(10000)),
			Projects:         new(int32(20)),
			Documents:        new(int32(100)),
			CallParticipants: new(int32(25)),
			CallHours:        new(int32(40)),
			Description:      new("For teams"),
			Features:         []plans.Feature{testFeature},
			Limits:           map[plans.LimitKey]int64{testLimit: 7},
		})
		require.NoError(t, err)
		assert.Equal(t, "premium", got.Name())
		assert.Equal(t, []plans.Feature{testFeature}, got.Features())
		assert.Equal(t, map[plans.LimitKey]int64{testLimit: 7}, got.Limits())
	})

	t.Run("happy path without limits", func(t *testing.T) {
		i, m := getInstance(t)

		dbPlan := testDBPlan()
		dbPlan.Name = "unlimited"
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertPlan").
			WithArgs("unlimited", pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgtype.Text{}).
			WillReturnRows(pgxmock.NewRows(planColumns).AddRow(planRow(dbPlan)...)).
			Times(1)
		m.write.ExpectExec("-- name: ReplacePlanFeatures").
			WithArgs(testPlanID, []string{}).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		expectContents(m.write, testPlanID, nil, nil)
		m.write.ExpectCommit()

		got, err := i.Create(t.Context(), plans.CreateParams{
			Name: "unlimited",
		})
		require.NoError(t, err)
		assert.Equal(t, "unlimited", got.Name())
	})

	t.Run("name conflict", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertPlan").
			WithArgs("taken", pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgtype.Text{}).
			WillReturnError(testhelpers.ViolationErr())
		m.write.ExpectRollback()

		got, err := i.Create(t.Context(), plans.CreateParams{
			Name: "taken",
		})
		require.ErrorIs(t, err, plans.ErrNameAlreadyExists)
		assert.Nil(t, got)
	})

	t.Run("database error", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertPlan").
			WithArgs("test", pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgtype.Text{}).
			WillReturnError(assert.AnError)
		m.write.ExpectRollback()

		got, err := i.Create(t.Context(), plans.CreateParams{
			Name: "test",
		})
		require.ErrorIs(t, err, db.ErrDB)
		assert.Nil(t, got)
	})

	t.Run("unknown feature", func(t *testing.T) {
		i, _ := getInstance(t)

		got, err := i.Create(t.Context(), plans.CreateParams{
			Name:     "test",
			Features: []plans.Feature{"nope"},
		})
		require.ErrorIs(t, err, plans.ErrUnknownFeature)
		assert.Nil(t, got)
	})

	t.Run("unknown limit", func(t *testing.T) {
		i, _ := getInstance(t)

		got, err := i.Create(t.Context(), plans.CreateParams{
			Name:   "test",
			Limits: map[plans.LimitKey]int64{"nope": 1},
		})
		require.ErrorIs(t, err, plans.ErrUnknownLimit)
		assert.Nil(t, got)
	})

	t.Run("call participants is a field, not a limit row", func(t *testing.T) {
		i, _ := getInstance(t)

		got, err := i.Create(t.Context(), plans.CreateParams{
			Name:   "test",
			Limits: map[plans.LimitKey]int64{plans.LimitCallParticipants: 3},
		})
		require.ErrorIs(t, err, plans.ErrUnknownLimit)
		assert.Nil(t, got)
	})
}
