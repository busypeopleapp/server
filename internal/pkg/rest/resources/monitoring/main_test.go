package monitoring_test

import (
	"testing"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest/resources/monitoring"
	monitoringMock "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/monitoring"
)

type mocks struct {
	health *monitoringMock.HealthChecker
}

func getInstance(t testing.TB) (*monitoring.Resources, *mocks) {
	t.Helper()

	h := monitoringMock.NewHealthChecker(t)

	return monitoring.New(h, zap.NewNop()), &mocks{health: h}
}
