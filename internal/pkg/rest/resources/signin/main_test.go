package signin_test

import (
	"testing"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest/resources/signin"
	signinMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/signin"
)

func getInstance(t testing.TB) (*signin.Resources, *signinMocks.SignIn) {
	t.Helper()
	s := signinMocks.NewSignIn(t)
	return signin.New(s, zap.NewNop()), s
}
