package plans_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/authctx"
	plansPkg "busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/rest/resources/plans"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandleDelete(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)

		id := types.NewIDV7Random()
		expectLocal(m, id)

		user := testhelpers.GetTestUser(t)
		admin := user.ID()
		m.workspaces.On("DeletePlan", mock.Anything, id, &admin).
			Return(nil).Once()

		_, err := r.HandleDelete(authctx.WithUser(t.Context(), user), plans.DeleteInput{
			ID: id,
		})
		require.NoError(t, err)
	})

	t.Run("error", func(t *testing.T) {
		r, m := getInstance(t)

		id := types.NewIDV7Random()
		expectLocal(m, id)

		m.workspaces.On("DeletePlan", mock.Anything, id, mock.Anything).
			Return(assert.AnError).Once()

		_, err := r.HandleDelete(t.Context(), plans.DeleteInput{
			ID: id,
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to delete plan")
	})

	t.Run("an unknown plan changes nothing", func(t *testing.T) {
		r, m := getInstance(t)

		id := types.NewIDV7Random()
		m.plans.On("Get", mock.Anything, id).Return(nil, plansPkg.ErrNoSuchPlan).Once()

		_, err := r.HandleDelete(t.Context(), plans.DeleteInput{
			ID: id,
		})
		require.NoError(t, err)
	})
}
