package saas_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/rest/resources/saas"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	saasPkg "busypeople.tech/server/internal/pkg/saas"
	"busypeople.tech/server/pkg/types"
)

func Test_Resources_HandlePutPlan(t *testing.T) {
	pro := plans.NewPlan(&repository.Plan{
		ID: types.NewIDV7Random(), Name: "Pro", Users: db.FromInt4(10), ExternalID: db.FromString("pro"),
	}, []plans.Feature{"calendars"}, map[plans.LimitKey]int64{"message_length": 2000})
	in := saas.PutPlanInput{
		ExternalID: "pro",
		Name:       "Pro",
		Users:      new(int32(10)),
		Features:   []string{"calendars"},
		Limits:     map[string]int64{"message_length": 2000},
	}
	spec := saasPkg.PlanSpec{
		Name:     "Pro",
		Users:    new(int32(10)),
		Features: []plans.Feature{"calendars"},
		Limits:   map[plans.LimitKey]int64{"message_length": 2000},
	}

	for name, created := range map[string]bool{"created is 201": true, "updated is 200": false} {
		t.Run(name, func(t *testing.T) {
			r, m := getInstance(t)
			m.saas.On("PutPlan", mock.Anything, "pro", spec).Return(pro, created, nil).Once()

			resp, err := r.HandlePutPlan(t.Context(), in)
			require.NoError(t, err)
			want := http.StatusOK
			if created {
				want = http.StatusCreated
			}
			assert.Equal(t, want, resp.StatusCode)
			out, ok := resp.Response.(saas.PlanOutput)
			require.True(t, ok)
			assert.Equal(t, "pro", out.ExternalID)
			assert.Equal(t, []string{"calendars"}, out.Features)
			assert.Equal(t, map[string]uint64{"message_length": 2000}, out.Limits)
			assert.Equal(t, new(uint32(10)), out.Users)
		})
	}

	for name, tc := range map[string]struct {
		err  error
		want resterrors.ErrorType
	}{
		"a name taken is 409":          {plans.ErrNameAlreadyExists, resterrors.Conflict},
		"a concurrent creation is 409": {plans.ErrUsedExternalID, resterrors.Conflict},
		"an unknown feature is 422":    {plans.ErrUnknownFeature, resterrors.InvalidRequest},
		"an unknown limit is 422":      {plans.ErrUnknownLimit, resterrors.InvalidRequest},
	} {
		t.Run(name, func(t *testing.T) {
			r, m := getInstance(t)
			m.saas.On("PutPlan", mock.Anything, "pro", spec).Return(nil, false, tc.err).Once()

			_, err := r.HandlePutPlan(t.Context(), in)
			var restErr *resterrors.Error
			require.ErrorAs(t, err, &restErr)
			assert.Equal(t, tc.want, restErr.Type)
		})
	}
}

func Test_Resources_HandleDeletePlan(t *testing.T) {
	t.Run("deletes it", func(t *testing.T) {
		r, m := getInstance(t)
		m.saas.On("DeletePlan", mock.Anything, "pro").Return(nil).Once()

		_, err := r.HandleDeletePlan(t.Context(), saas.PlanInput{ExternalID: "pro"})
		require.NoError(t, err)
	})

	t.Run("a plan workspaces have is 409", func(t *testing.T) {
		r, m := getInstance(t)
		m.saas.On("DeletePlan", mock.Anything, "pro").Return(saasPkg.ErrPlanInUse).Once()

		_, err := r.HandleDeletePlan(t.Context(), saas.PlanInput{ExternalID: "pro"})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Conflict, restErr.Type)
	})

	t.Run("another failure is returned", func(t *testing.T) {
		r, m := getInstance(t)
		m.saas.On("DeletePlan", mock.Anything, "pro").Return(assert.AnError).Once()

		_, err := r.HandleDeletePlan(t.Context(), saas.PlanInput{ExternalID: "pro"})
		require.ErrorIs(t, err, assert.AnError)
	})
}
