package monitoring_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest"
)

// An app too old for the instance still reads the server's version, to
// tell its user.
func TestResources_VersionTakesAnyAppVersion(t *testing.T) {
	r, _ := getInstance(t)
	s := rest.New(nil, nil, nil, nil, nil, nil, nil, nil, rest.Config{}, zap.NewNop())
	r.RegisterVersionRoute(s)

	routes := s.Routes()
	require.Len(t, routes, 1)
	assert.True(t, routes[0].AnyAppVersion)
}
