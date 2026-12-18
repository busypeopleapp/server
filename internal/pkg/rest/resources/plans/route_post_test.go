package plans_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	plansPkg "busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/rest/resources/plans"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
)

func Test_Resource_HandlePost(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)

		q := mockPlan(t)

		m.plans.On("Create", mock.Anything, plansPkg.CreateParams{
			Name: "premium",
		}, mock.Anything).Return(q, nil).Once()

		resp, err := r.HandlePost(t.Context(), plans.PostInput{
			Name: "premium",
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)

		out, ok := resp.Response.(plans.PlanOutput)
		require.True(t, ok)
		assert.Equal(t, "premium", out.Name)
	})

	t.Run("happy path with limits", func(t *testing.T) {
		r, m := getInstance(t)

		q := mockPlan(t)

		m.plans.On("Create", mock.Anything, plansPkg.CreateParams{
			Name:  "basic",
			Users: new(int32(10)),
		}, mock.Anything).Return(q, nil).Once()

		resp, err := r.HandlePost(t.Context(), plans.PostInput{
			Name:  "basic",
			Users: new(int32(10)),
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
	})

	t.Run("name conflict", func(t *testing.T) {
		r, m := getInstance(t)

		m.plans.On("Create", mock.Anything, plansPkg.CreateParams{
			Name: "taken",
		}, mock.Anything).Return(nil, plansPkg.ErrNameAlreadyExists).Once()

		_, err := r.HandlePost(t.Context(), plans.PostInput{
			Name: "taken",
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Conflict, restErr.Type)
	})

	t.Run("database error", func(t *testing.T) {
		r, m := getInstance(t)

		m.plans.On("Create", mock.Anything, plansPkg.CreateParams{
			Name: "test",
		}, mock.Anything).Return(nil, db.ErrDB).Once()

		_, err := r.HandlePost(t.Context(), plans.PostInput{
			Name: "test",
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to create plan")
	})
}
