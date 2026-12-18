package oauth_test

import (
	"testing"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resources/oauth"
	oauthMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/oauth"
)

func getInstance(t testing.TB) (*oauth.Resources, *oauthMocks.OAuth) {
	t.Helper()
	m := oauthMocks.NewOAuth(t)
	return oauth.New(m, rest.Config{PublicURL: publicURL + "/"}, zap.NewNop()), m
}

// publicURL is where the tests' API is reached.
const publicURL = "https://api.example"
