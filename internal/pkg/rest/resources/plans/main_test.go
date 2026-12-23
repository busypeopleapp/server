package plans_test

import (
	"testing"

	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db/repository"
	plansPkg "busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/rest/resources/plans"
	"busypeople.tech/server/pkg/types"
	plansMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/plans"
)

type mocks struct {
	plans      *plansMocks.Plans
	workspaces *plansMocks.Workspaces
}

func getInstance(t testing.TB) (*plans.Resources, *mocks) {
	t.Helper()

	m := mocks{
		plans:      plansMocks.NewPlans(t),
		workspaces: plansMocks.NewWorkspaces(t),
	}

	t.Cleanup(func() {
		m.plans.AssertExpectations(t)
	})

	instance := plans.New(m.plans, m.workspaces, zap.NewNop())

	return instance, &m
}

// expectLocal expects the plan to be read, as a local plan the instance
// admins may change.
func expectLocal(m *mocks, id types.IDV7) {
	m.plans.On("Get", mock.Anything, id).
		Return(plansPkg.NewPlan(&repository.Plan{ID: id, Name: "local"}, nil, nil), nil).Once()
}
