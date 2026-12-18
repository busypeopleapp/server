package validations_test

import (
	"testing"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest/resources/validations"
	validationsMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/validations"
)

type mocks struct {
	auth *validationsMocks.Auth
}

func getInstance(t testing.TB) (*validations.Resources, *mocks) {
	t.Helper()

	m := mocks{
		auth: validationsMocks.NewAuth(t),
	}

	t.Cleanup(func() {
		m.auth.AssertExpectations(t)
	})

	instance := validations.New(m.auth, zap.NewNop())

	return instance, &m
}
