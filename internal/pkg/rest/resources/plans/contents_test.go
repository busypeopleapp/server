package plans_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	plansPkg "busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/rest/resources/plans"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

const (
	testFeature plansPkg.Feature  = "rest_test_feature"
	testLimit   plansPkg.LimitKey = "rest_test_limit"
)

func init() {
	if err := plansPkg.RegisterFeature(plansPkg.FeatureInfo{
		Key: testFeature, Title: "Test feature", Description: "A feature",
	}); err != nil {
		panic(err)
	}
	if err := plansPkg.RegisterLimit(plansPkg.LimitInfo{Key: testLimit, Title: "Test limit"}); err != nil {
		panic(err)
	}
}

func Test_Resource_PlanContents(t *testing.T) {
	t.Run("POST passes features and limits, and outputs them", func(t *testing.T) {
		r, m := getInstance(t)

		plan := plansPkg.NewPlan(&repository.Plan{ID: types.NewIDV7Random(), Name: "premium"},
			[]plansPkg.Feature{testFeature}, map[plansPkg.LimitKey]int64{testLimit: 3})
		m.plans.On("Create", mock.Anything, plansPkg.CreateParams{
			Name:     "premium",
			Features: []plansPkg.Feature{testFeature},
			Limits:   map[plansPkg.LimitKey]int64{testLimit: 3},
		}, mock.Anything).Return(plan, nil).Once()

		resp, err := r.HandlePost(t.Context(), plans.PostInput{
			Name:     "premium",
			Features: []string{string(testFeature)},
			Limits:   map[string]int64{string(testLimit): 3},
		})
		require.NoError(t, err)
		out, ok := resp.Response.(plans.PlanOutput)
		require.True(t, ok)
		assert.Equal(t, []string{string(testFeature)}, out.Features)
		assert.Equal(t, map[string]uint64{string(testLimit): 3}, out.Limits)
	})

	t.Run("PATCH passes features and limits", func(t *testing.T) {
		r, m := getInstance(t)

		id := types.NewIDV7Random()
		expectLocal(m, id)
		m.plans.On("Update", mock.Anything, id, plansPkg.UpdateParams{
			Features: &[]plansPkg.Feature{},
			Limits:   map[plansPkg.LimitKey]*int64{testLimit: nil},
		}, mock.Anything).Return(mockPlan(t), nil).Once()

		m.plans.On("WorkspacesCount", mock.Anything, mock.Anything).Return(int64(0), nil).Once()
		resp, err := r.HandlePatch(t.Context(), plans.PatchInput{
			ID:       id,
			Features: &[]string{},
			Limits:   map[string]*int64{string(testLimit): nil},
		})
		require.NoError(t, err)
		out, ok := resp.Response.(plans.PlanOutput)
		require.True(t, ok)
		assert.Empty(t, out.Features)
		assert.NotNil(t, out.Limits)
	})

	t.Run("unknown features and limits are 422 on their field", func(t *testing.T) {
		for field, domainErr := range map[string]error{
			"features": plansPkg.ErrUnknownFeature,
			"limits":   plansPkg.ErrUnknownLimit,
		} {
			r, m := getInstance(t)
			m.plans.On("Create", mock.Anything, mock.Anything, mock.Anything).Return(nil, domainErr).Once()

			_, err := r.HandlePost(t.Context(), plans.PostInput{Name: "x"})
			var restErr *resterrors.Error
			require.ErrorAs(t, err, &restErr)
			assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
			assert.Contains(t, restErr.Fields, field)
		}
	})
}

func Test_Resource_HandleGetEntries(t *testing.T) {
	r, _ := getInstance(t)

	resp, err := r.HandleGetFeatures(t.Context(), plans.EntriesInput{})
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	out, ok := resp.Response.(plans.EntriesOutput)
	require.True(t, ok)
	assert.Contains(t, out.List, plans.EntryOutput{
		Key: string(testFeature), Title: "Test feature", Description: "A feature",
	})

	resp, err = r.HandleGetLimits(t.Context(), plans.EntriesInput{})
	require.NoError(t, err)
	out, ok = resp.Response.(plans.EntriesOutput)
	require.True(t, ok)
	assert.Contains(t, out.List, plans.EntryOutput{Key: string(testLimit), Title: "Test limit"})
	for _, e := range out.List {
		assert.NotEqual(t, string(plansPkg.LimitCallParticipants), e.Key, "call_participants is a field of its own")
	}
}
