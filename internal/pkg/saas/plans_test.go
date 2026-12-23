package saas_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/saas"
	"busypeople.tech/server/pkg/types"
)

// managedPlan is the plan "pro" as the SaaS last sent it.
func managedPlan() *plans.Plan {
	return plans.NewPlan(&repository.Plan{
		ID:         types.NewIDV7Random(),
		Name:       "Pro",
		Users:      db.FromInt4(10),
		ExternalID: db.FromString("pro"),
	}, []plans.Feature{"calendars"}, map[plans.LimitKey]int64{"message_length": 2000})
}

// proSpec is the spec of managedPlan.
func proSpec() saas.PlanSpec {
	return saas.PlanSpec{
		Name:     "Pro",
		Users:    new(int32(10)),
		Features: []plans.Feature{"calendars"},
		Limits:   map[plans.LimitKey]int64{"message_length": 2000},
	}
}

func Test_Instance_PutPlan(t *testing.T) {
	t.Run("an unknown plan is created under its external id", func(t *testing.T) {
		i, m := getInstance(t)
		created := managedPlan()
		m.plans.On("GetByExternalID", mock.Anything, "pro").Return(nil, plans.ErrNoSuchPlan).Once()
		m.plans.On("Create", mock.Anything, plans.CreateParams{
			Name:       "Pro",
			Users:      new(int32(10)),
			Features:   []plans.Feature{"calendars"},
			Limits:     map[plans.LimitKey]int64{"message_length": 2000},
			ExternalID: new("pro"),
		}).Return(created, nil).Once()

		p, isNew, err := i.PutPlan(t.Context(), "pro", proSpec())
		require.NoError(t, err)
		assert.True(t, isNew)
		assert.Same(t, created, p)
	})

	t.Run("the same plan sent again changes nothing", func(t *testing.T) {
		i, m := getInstance(t)
		existing := managedPlan()
		m.plans.On("GetByExternalID", mock.Anything, "pro").Return(existing, nil).Once()

		p, isNew, err := i.PutPlan(t.Context(), "pro", proSpec())
		require.NoError(t, err)
		assert.False(t, isNew)
		assert.Same(t, existing, p)
	})

	t.Run("a changed plan is brought to the spec, what it leaves out removed", func(t *testing.T) {
		i, m := getInstance(t)
		existing := managedPlan()
		updated := managedPlan()
		m.plans.On("GetByExternalID", mock.Anything, "pro").Return(existing, nil).Once()
		m.plans.On("Update", mock.Anything, existing.ID(), plans.UpdateParams{
			Name:             new("Pro+"),
			Users:            new(int32(-1)),
			Storage:          new(int64(5)),
			Messages:         new(int64(-1)),
			Projects:         new(int32(-1)),
			Documents:        new(int32(-1)),
			CallParticipants: new(int32(-1)),
			CallHours:        new(int32(-1)),
			Description:      new("For bigger teams"),
			Features:         &[]plans.Feature{},
			Limits:           map[plans.LimitKey]*int64{"message_length": nil},
		}).Return(updated, nil).Once()

		p, isNew, err := i.PutPlan(t.Context(), "pro", saas.PlanSpec{
			Name: "Pro+", Storage: new(int64(5)), Description: new("For bigger teams"),
		})
		require.NoError(t, err)
		assert.False(t, isNew)
		assert.Same(t, updated, p)
	})

	t.Run("errors of the plans are returned", func(t *testing.T) {
		i, m := getInstance(t)
		m.plans.On("GetByExternalID", mock.Anything, "pro").Return(nil, plans.ErrNoSuchPlan).Once()
		m.plans.On("Create", mock.Anything, mock.Anything).Return(nil, plans.ErrNameAlreadyExists).Once()

		_, _, err := i.PutPlan(t.Context(), "pro", proSpec())
		require.ErrorIs(t, err, plans.ErrNameAlreadyExists)
	})
}

func Test_Instance_DeletePlan(t *testing.T) {
	t.Run("an unknown plan is already deleted", func(t *testing.T) {
		i, m := getInstance(t)
		m.plans.On("GetByExternalID", mock.Anything, "pro").Return(nil, plans.ErrNoSuchPlan).Once()

		require.NoError(t, i.DeletePlan(t.Context(), "pro"))
	})

	t.Run("a plan workspaces have is kept", func(t *testing.T) {
		i, m := getInstance(t)
		existing := managedPlan()
		m.plans.On("GetByExternalID", mock.Anything, "pro").Return(existing, nil).Once()
		m.plans.On("WorkspacesCount", mock.Anything, existing.ID()).Return(int64(2), nil).Once()

		require.ErrorIs(t, i.DeletePlan(t.Context(), "pro"), saas.ErrPlanInUse)
	})

	t.Run("a plan given to a workspace since the count is kept", func(t *testing.T) {
		i, m := getInstance(t)
		existing := managedPlan()
		m.plans.On("GetByExternalID", mock.Anything, "pro").Return(existing, nil).Once()
		m.plans.On("WorkspacesCount", mock.Anything, existing.ID()).Return(int64(0), nil).Once()
		m.plans.On("Delete", mock.Anything, existing.ID()).Return(plans.ErrPlanInUse).Once()

		require.ErrorIs(t, i.DeletePlan(t.Context(), "pro"), saas.ErrPlanInUse)
	})

	t.Run("an unused plan is deleted", func(t *testing.T) {
		i, m := getInstance(t)
		existing := managedPlan()
		m.plans.On("GetByExternalID", mock.Anything, "pro").Return(existing, nil).Once()
		m.plans.On("WorkspacesCount", mock.Anything, existing.ID()).Return(int64(0), nil).Once()
		m.plans.On("Delete", mock.Anything, existing.ID()).Return(nil).Once()

		require.NoError(t, i.DeletePlan(t.Context(), "pro"))
	})
}
