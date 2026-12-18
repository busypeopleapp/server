package plans_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_Update(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, m := getInstance(t)

		dbPlan := testDBPlan()
		dbPlan.Name = "updated"
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdatePlan").
			WithArgs(testPlanID, db.FromString("updated"), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows(planColumns).AddRow(planRow(dbPlan)...)).
			Times(1)
		expectContents(m.write, testPlanID, nil, nil)
		m.write.ExpectCommit()

		m.cache.On("Delete", t.Context(), planCacheKey(testPlanID)).Return(nil).Once()

		got, err := i.Update(t.Context(), testPlanID, plans.UpdateParams{
			Name: new("updated"),
		})
		require.NoError(t, err)
		assert.Equal(t, "updated", got.Name())
	})

	t.Run("set limits to nil with negative value", func(t *testing.T) {
		i, m := getInstance(t)

		dbPlan := testDBPlan()
		dbPlan.Users = pgtype.Int4{}
		dbPlan.Storage = pgtype.Int8{}
		dbPlan.Messages = pgtype.Int8{}
		dbPlan.Projects = pgtype.Int4{}
		dbPlan.Documents = pgtype.Int4{}
		dbPlan.CallParticipants = pgtype.Int4{}
		dbPlan.CallHours = pgtype.Int4{}
		m.write.ExpectBegin()
		expectBefore(m, testDBPlan(), nil, nil)
		m.write.ExpectQuery("-- name: UpdatePlan").
			WithArgs(testPlanID, pgxmock.AnyArg(), db.FromInt4(-1), db.FromInt8(-1), db.FromInt8(-1), db.FromInt4(-1), db.FromInt4(-1), db.FromInt4(-1), db.FromInt4(-1), pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows(planColumns).AddRow(planRow(dbPlan)...)).
			Times(1)
		expectContents(m.write, testPlanID, nil, nil)
		expectPublished(t, m, func(msg *messages.PlanUpdated) {
			assert.Equal(t, int64(25), msg.Before.Limits[string(plans.LimitCallParticipants)])
			assert.NotContains(t, msg.After.Limits, string(plans.LimitCallParticipants))
		})
		m.write.ExpectCommit()

		m.cache.On("Delete", t.Context(), planCacheKey(testPlanID)).Return(nil).Once()

		got, err := i.Update(t.Context(), testPlanID, plans.UpdateParams{
			Users:            new(int32(-1)),
			Storage:          new(int64(-1)),
			Messages:         new(int64(-1)),
			Projects:         new(int32(-1)),
			Documents:        new(int32(-1)),
			CallParticipants: new(int32(-1)),
			CallHours:        new(int32(-1)),
		})
		require.NoError(t, err)
		assert.Nil(t, got.Users())
		assert.Nil(t, got.Storage())
		assert.Nil(t, got.Messages())
		assert.Nil(t, got.Projects())
		assert.Nil(t, got.Documents())
		assert.Nil(t, got.CallParticipants())
		assert.Nil(t, got.CallHours())
	})

	t.Run("not found", func(t *testing.T) {
		i, m := getInstance(t)

		id := types.NewIDV7Random()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdatePlan").
			WithArgs(id, pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnError(db.ErrNoRows)
		m.write.ExpectRollback()

		got, err := i.Update(t.Context(), id, plans.UpdateParams{})
		require.ErrorIs(t, err, plans.ErrNoSuchPlan)
		assert.Nil(t, got)
	})

	t.Run("name conflict", func(t *testing.T) {
		i, m := getInstance(t)

		id := types.NewIDV7Random()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdatePlan").
			WithArgs(id, db.FromString("taken"), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnError(testhelpers.ViolationErr())
		m.write.ExpectRollback()

		got, err := i.Update(t.Context(), id, plans.UpdateParams{
			Name: new("taken"),
		})
		require.ErrorIs(t, err, plans.ErrNameAlreadyExists)
		assert.Nil(t, got)
	})

	t.Run("database error", func(t *testing.T) {
		i, m := getInstance(t)

		id := types.NewIDV7Random()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdatePlan").
			WithArgs(id, pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnError(assert.AnError)
		m.write.ExpectRollback()

		got, err := i.Update(t.Context(), id, plans.UpdateParams{})
		require.ErrorIs(t, err, db.ErrDB)
		assert.Nil(t, got)
	})

	t.Run("features and limits", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		expectBefore(m, testDBPlan(), []string{"other"}, map[string]int64{string(testLimit): 20})
		m.write.ExpectQuery("-- name: UpdatePlan").
			WithArgs(testPlanID, pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows(planColumns).AddRow(planRow(testDBPlan())...))
		m.write.ExpectExec("-- name: ReplacePlanFeatures").
			WithArgs(testPlanID, []string{string(testFeature)}).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectExec("-- name: UpsertPlanLimit").
			WithArgs(testPlanID, string(testLimit), int64(9)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		expectContents(m.write, testPlanID, []string{string(testFeature)}, map[string]int64{string(testLimit): 9})
		expectPublished(t, m, func(msg *messages.PlanUpdated) {
			assert.Equal(t, testPlanID, msg.PlanID)
			assert.True(t, msg.Before.Planned)
			assert.Equal(t, []string{"other"}, msg.Before.Features)
			assert.Equal(t, int64(20), msg.Before.Limits[string(testLimit)])
			assert.Equal(t, []string{string(testFeature)}, msg.After.Features)
			assert.Equal(t, int64(9), msg.After.Limits[string(testLimit)])
		})
		m.write.ExpectCommit()
		m.cache.On("Delete", t.Context(), planCacheKey(testPlanID)).Return(nil).Once()

		got, err := i.Update(t.Context(), testPlanID, plans.UpdateParams{
			Features: &[]plans.Feature{testFeature},
			Limits:   map[plans.LimitKey]*int64{testLimit: new(int64(9))},
		})
		require.NoError(t, err)
		assert.Equal(t, []plans.Feature{testFeature}, got.Features())
		assert.Equal(t, map[plans.LimitKey]int64{testLimit: 9}, got.Limits())
	})

	t.Run("removing a limit", func(t *testing.T) {
		for name, value := range map[string]*int64{"null": nil, "negative": new(int64(-1))} {
			t.Run(name, func(t *testing.T) {
				i, m := getInstance(t)

				m.write.ExpectBegin()
				expectBefore(m, testDBPlan(), nil, nil)
				m.write.ExpectQuery("-- name: UpdatePlan").
					WithArgs(testPlanID, pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
					WillReturnRows(pgxmock.NewRows(planColumns).AddRow(planRow(testDBPlan())...))
				m.write.ExpectExec("-- name: DeletePlanLimit").
					WithArgs(testPlanID, string(testLimit)).
					WillReturnResult(pgxmock.NewResult("DELETE", 1))
				expectContents(m.write, testPlanID, nil, nil)
				expectPublished(t, m, nil)
				m.write.ExpectCommit()
				m.cache.On("Delete", t.Context(), planCacheKey(testPlanID)).Return(nil).Once()

				got, err := i.Update(t.Context(), testPlanID, plans.UpdateParams{
					Limits: map[plans.LimitKey]*int64{testLimit: value},
				})
				require.NoError(t, err)
				assert.Empty(t, got.Limits())
			})
		}
	})

	t.Run("unknown feature", func(t *testing.T) {
		i, _ := getInstance(t)

		got, err := i.Update(t.Context(), testPlanID, plans.UpdateParams{
			Features: &[]plans.Feature{"nope"},
		})
		require.ErrorIs(t, err, plans.ErrUnknownFeature)
		assert.Nil(t, got)
	})

	t.Run("unknown limit", func(t *testing.T) {
		i, _ := getInstance(t)

		got, err := i.Update(t.Context(), testPlanID, plans.UpdateParams{
			Limits: map[plans.LimitKey]*int64{"nope": nil},
		})
		require.ErrorIs(t, err, plans.ErrUnknownLimit)
		assert.Nil(t, got)
	})
}

// expectBefore expects the plan to be read before it is updated.
func expectBefore(m *mocks, row *repository.Plan, features []string, limits map[string]int64) {
	m.write.ExpectQuery("-- name: SelectPlanByID").WithArgs(row.ID).
		WillReturnRows(pgxmock.NewRows(planColumns).AddRow(planRow(row)...))
	expectContents(m.write, row.ID, features, limits)
}

// expectPublished expects the plan change to be published in the
// transaction, checking it with `check` when given.
func expectPublished(t *testing.T, m *mocks, check func(*messages.PlanUpdated)) {
	t.Helper()
	m.broker.On("Publish", mock.Anything, broker.ChannelNormal, mock.AnythingOfType("*messages.PlanUpdated"),
		mock.Anything).Return(types.NewIDV7Random(), nil).Run(func(args mock.Arguments) {
		if check != nil {
			check(args.Get(2).(*messages.PlanUpdated))
		}
	}).Once()
}

func Test_Instance_Update_Description(t *testing.T) {
	t.Run("an empty description removes it", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdatePlan").
			WithArgs(testPlanID, pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), db.FromString("")).
			WillReturnRows(pgxmock.NewRows(planColumns).AddRow(planRow(testDBPlan())...))
		expectContents(m.write, testPlanID, nil, nil)
		m.write.ExpectCommit()
		m.cache.On("Delete", t.Context(), planCacheKey(testPlanID)).Return(nil).Once()

		got, err := i.Update(t.Context(), testPlanID, plans.UpdateParams{Description: new("")})
		require.NoError(t, err)
		assert.Nil(t, got.Description())
	})
}
