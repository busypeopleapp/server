package identities_test

import (
	"testing"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest/resources/identities"
	identitiesMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/identities"
)

func getInstance(t testing.TB) (*identities.Resources, *identitiesMocks.SignIn) {
	t.Helper()
	s := identitiesMocks.NewSignIn(t)
	return identities.New(s, zap.NewNop()), s
}
