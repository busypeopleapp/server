package testhelpers

import (
	"maps"
	"testing"

	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/viaapprest"
	"busypeople.tech/server/pkg/types"
	viaapprestMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/viaapprest"
)

// TestPublicURL is the public URL of the API in tests.
const TestPublicURL = "https://api.example.com"

// GetTestApps is the resolver of the AI apps content was written with, as
// REST resources take it. Its apps have logos of the hashes given (none
// by default); the logos are read at most once per test.
func GetTestApps(t testing.TB, logoHashes ...map[types.IDV7]string) *viaapprest.Resolver {
	t.Helper()
	hashes := map[types.IDV7]string{}
	for _, h := range logoHashes {
		maps.Copy(hashes, h)
	}
	logos := viaapprestMocks.NewLogos(t)
	logos.On("LogoHashes", mock.Anything, mock.Anything).Return(hashes, nil).Maybe()
	return viaapprest.New(logos, rest.Config{PublicURL: TestPublicURL}, zap.NewNop())
}
