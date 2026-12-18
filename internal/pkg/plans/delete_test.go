package plans_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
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
