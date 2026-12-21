package monitoring_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest"
)

// The orchestrator's probes come anonymously, often all from the node's
// address: a rate limit on them takes the pods out of service.
func TestResources_ProbesAreNotRateLimited(t *testing.T) {
	r, _ := getInstance(t)
	s := rest.New(nil, nil, nil, nil, nil, nil, nil, nil, rest.Config{}, zap.NewNop())
	r.RegisterLivenessRoute(s)
	r.RegisterReadinessRoute(s)

	probes := 0
	for _, opts := range s.Routes() {
		if !strings.HasPrefix(opts.Path, "/monitoring/") {
			continue
		}
		probes++
		assert.True(t, opts.RatelimitAnonymousDisabled, "%s %s is rate limited", opts.Method, opts.Path)
	}
	require.Equal(t, 2, probes)
}
