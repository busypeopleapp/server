package saas_test

import (
	"testing"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest/resources/saas"
	saasMock "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/saas"
)

type mocks struct {
	saas *saasMock.SaaS
}

func getInstance(t *testing.T) (*saas.Resources, *mocks) {
	t.Helper()
	m := &mocks{saas: saasMock.NewSaaS(t)}
	return saas.New(m.saas, zap.NewNop()), m
}
