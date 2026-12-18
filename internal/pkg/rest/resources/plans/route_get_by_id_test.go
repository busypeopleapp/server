package plans_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	plansPkg "busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/rest/resources/plans"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func mockPlan(t *testing.T) *plansPkg.Plan {
	t.Helper()

	return plansPkg.PlanFromDB(&repository.Plan{
		ID:        types.NewIDV7Random(),
		Name:      "premium",
		Users:     db.FromInt4(50),
		Storage:   db.FromInt8(1073741824),
		Messages:  db.FromInt8(10000),
		Projects:  db.FromInt4(20),
		Documents: db.FromInt4(100),
		CreatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
	})
}

func Test_Resource_HandleGetByID(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)

		q := mockPlan(t)
		id := q.ID()

		m.plans.On("Get", mock.Anything, id, mock.Anything).
			Return(q, nil).Once()
		m.plans.On("WorkspacesCount", mock.Anything, id).Return(int64(2), nil).Once()

		resp, err := r.HandleGetByID(t.Context(), plans.GetInput{
			ID: id,
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(plans.PlanOutput)
		require.True(t, ok)
		assert.Equal(t, uint64(2), out.Workspaces)
		assert.Equal(t, id, out.ID)
		assert.Equal(t, "premium", out.Name)
	})

	t.Run("not found", func(t *testing.T) {
		r, m := getInstance(t)

		id := types.NewIDV7Random()

		m.plans.On("Get", mock.Anything, id, mock.Anything).
			Return(nil, plansPkg.ErrNoSuchPlan).Once()

		_, err := r.HandleGetByID(t.Context(), plans.GetInput{
			ID: id,
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("database error", func(t *testing.T) {
		r, m := getInstance(t)

		id := types.NewIDV7Random()

		m.plans.On("Get", mock.Anything, id, mock.Anything).
			Return(nil, db.ErrDB).Once()

		_, err := r.HandleGetByID(t.Context(), plans.GetInput{
			ID: id,
		})
		require.ErrorIs(t, err, db.ErrDB)
	})
}
