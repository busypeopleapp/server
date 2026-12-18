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
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandleGet(t *testing.T) {
	t.Run("happy path no filters", func(t *testing.T) {
		r, m := getInstance(t)

		q1 := mockPlan(t)
		q2 := mockPlan(t)

		m.plans.On("List", mock.Anything, plansPkg.ListParams{}, mock.Anything).
			Return([]*plansPkg.Plan{q1, q2}, int64(2), nil).Once()

		resp, err := r.HandleGet(t.Context(), plans.ListInput{})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(plans.PlansOutput)
		require.True(t, ok)
		assert.Len(t, out.List, 2)
	})

	t.Run("happy path with name filter", func(t *testing.T) {
		r, m := getInstance(t)

		q := mockPlan(t)
		name := "premium"

		m.plans.On("List", mock.Anything, plansPkg.ListParams{Name: &name}, mock.Anything).
			Return([]*plansPkg.Plan{q}, int64(1), nil).Once()

		resp, err := r.HandleGet(t.Context(), plans.ListInput{
			Name: "premium",
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(plans.PlansOutput)
		require.True(t, ok)
		assert.Len(t, out.List, 1)
	})

	t.Run("empty result", func(t *testing.T) {
		r, m := getInstance(t)

		m.plans.On("List", mock.Anything, plansPkg.ListParams{}, mock.Anything).
			Return([]*plansPkg.Plan{}, int64(0), nil).Once()

		resp, err := r.HandleGet(t.Context(), plans.ListInput{})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(plans.PlansOutput)
		require.True(t, ok)
		assert.Empty(t, out.List)
	})

	t.Run("database error", func(t *testing.T) {
		r, m := getInstance(t)

		m.plans.On("List", mock.Anything, plansPkg.ListParams{}, mock.Anything).
			Return(nil, int64(0), db.ErrDB).Once()

		_, err := r.HandleGet(t.Context(), plans.ListInput{})
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to list plans")
	})
}

func Test_Resource_HandleGet_Description(t *testing.T) {
	r, m := getInstance(t)

	q := plansPkg.NewPlan(&repository.Plan{ID: types.NewIDV7Random(), Name: "team",
		Description: db.FromString("For teams")}, nil, nil)
	m.plans.On("List", mock.Anything, mock.Anything, mock.Anything).
		Return([]*plansPkg.Plan{q}, int64(1), nil).Once()

	resp, err := r.HandleGet(
		t.Context(),
		plans.ListInput{PaginationInput: testhelpers.GetTestPaginationInput(t, 0, 10)},
	)
	require.NoError(t, err)
	out, ok := resp.Response.(plans.PlansOutput)
	require.True(t, ok)
	require.Len(t, out.List, 1)
	assert.Equal(t, "For teams", *out.List[0].Description)
}
