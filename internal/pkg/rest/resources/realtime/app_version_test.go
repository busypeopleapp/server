package realtime_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest"
)

// An app too old for the instance gets no realtime ticket, so no socket.
func TestResources_TicketRefusesOldApps(t *testing.T) {
	r, _ := getInstance(t)
	s := rest.New(nil, nil, nil, nil, nil, nil, nil, nil, rest.Config{}, zap.NewNop())
	r.RegisterPostTicketRoute(s)

	routes := s.Routes()
	require.Len(t, routes, 1)
	assert.False(t, routes[0].AnyAppVersion)
}
