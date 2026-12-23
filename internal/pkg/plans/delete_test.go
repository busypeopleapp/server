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
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_Delete(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectExec("-- name: DeletePlan").
			WithArgs(testPlanID).
			WillReturnResult(pgxmock.NewResult("DELETE", 1)).
			Times(1)

		m.cache.On("Delete", t.Context(), planCacheKey(testPlanID)).Return(nil).Once()

		err := i.Delete(t.Context(), testPlanID)
		require.NoError(t, err)
	})

	t.Run("a plan workspaces have is refused", func(t *testing.T) {
		for _, code := range []string{pgerrcode.RestrictViolation, pgerrcode.ForeignKeyViolation} {
			i, m := getInstance(t)
			m.write.ExpectExec("-- name: DeletePlan").
				WithArgs(testPlanID).
				WillReturnError(&pgconn.PgError{Code: code})

			require.ErrorIs(t, i.Delete(t.Context(), testPlanID), plans.ErrPlanInUse, code)
		}
	})

	t.Run("in a transaction, the cache is left to the caller", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)
		m.write.ExpectExec("-- name: DeletePlan").
			WithArgs(testPlanID).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))

		require.NoError(t, i.Delete(t.Context(), testPlanID, tx))
	})

	t.Run("database error", func(t *testing.T) {
		i, m := getInstance(t)

		id := types.NewIDV7Random()
		m.write.ExpectExec("-- name: DeletePlan").
			WithArgs(id).
			WillReturnError(assert.AnError)

		err := i.Delete(t.Context(), id)
		require.ErrorIs(t, err, db.ErrDB)
	})
}
