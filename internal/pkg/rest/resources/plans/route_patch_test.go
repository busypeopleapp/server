package plans_test

import (
	"net/http"
	"testing"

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

func Test_Resource_HandlePatch(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)

		q := mockPlan(t)
		id := q.ID()
		expectLocal(m, id)

		m.plans.On("Update", mock.Anything, id, plansPkg.UpdateParams{
			Name: new("updated"),
		}, mock.Anything).Return(q, nil).Once()

		m.plans.On("WorkspacesCount", mock.Anything, mock.Anything).Return(int64(0), nil).Once()
		resp, err := r.HandlePatch(t.Context(), plans.PatchInput{
			ID:   id,
			Name: new("updated"),
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(plans.PlanOutput)
		require.True(t, ok)
		assert.Equal(t, id, out.ID)
	})

	t.Run("not found", func(t *testing.T) {
		r, m := getInstance(t)

		id := types.NewIDV7Random()
		expectLocal(m, id)

		m.plans.On("Update", mock.Anything, id, plansPkg.UpdateParams{}, mock.Anything).
			Return(nil, plansPkg.ErrNoSuchPlan).Once()

		_, err := r.HandlePatch(t.Context(), plans.PatchInput{
			ID: id,
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("name conflict", func(t *testing.T) {
		r, m := getInstance(t)

		id := types.NewIDV7Random()
		expectLocal(m, id)

		m.plans.On("Update", mock.Anything, id, plansPkg.UpdateParams{
			Name: new("taken"),
		}, mock.Anything).Return(nil, plansPkg.ErrNameAlreadyExists).Once()

		_, err := r.HandlePatch(t.Context(), plans.PatchInput{
			ID:   id,
			Name: new("taken"),
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Conflict, restErr.Type)
	})

	t.Run("database error", func(t *testing.T) {
		r, m := getInstance(t)

		id := types.NewIDV7Random()
		expectLocal(m, id)

		m.plans.On("Update", mock.Anything, id, plansPkg.UpdateParams{}, mock.Anything).
			Return(nil, db.ErrDB).Once()

		_, err := r.HandlePatch(t.Context(), plans.PatchInput{
			ID: id,
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to update plan")
	})
}

func Test_Resource_HandlePatch_managed(t *testing.T) {
	t.Run("a plan the SaaS manages is refused", func(t *testing.T) {
		r, m := getInstance(t)
		id := types.NewIDV7Random()
		m.plans.On("Get", mock.Anything, id).Return(plansPkg.NewPlan(&repository.Plan{
			ID: id, Name: "managed", ExternalID: db.FromString("pro"),
		}, nil, nil), nil).Once()

		_, err := r.HandlePatch(t.Context(), plans.PatchInput{ID: id, Name: new("updated")})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.SaaSManaged, restErr.Type)
	})

	t.Run("an unknown plan is not found", func(t *testing.T) {
		r, m := getInstance(t)
		id := types.NewIDV7Random()
		m.plans.On("Get", mock.Anything, id).Return(nil, plansPkg.ErrNoSuchPlan).Once()

		_, err := r.HandlePatch(t.Context(), plans.PatchInput{ID: id, Name: new("updated")})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})
}
