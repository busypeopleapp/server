package rest_test

import (
	"net"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/appversion"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/cors"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/middlewares/ratelimit"
	"busypeople.tech/server/internal/pkg/rest/middlewares/saas"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
)

func TestServer_Start(t *testing.T) {
	t.Parallel()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	address := listener.Addr().String()
	logger := zap.NewNop()
	s := rest.New(
		appversion.New(nil, logger),
		nil,
		auth.New(nil, nil, nil, nil, logger),
		cors.New(cors.Config{}, logger),
		locale.New(logger),
		ratelimit.New(ratelimit.Config{}, nil, logger),
		saas.New(nil),
		workspace.New(nil, nil, nil, nil, nil, logger),
		rest.Config{BindAddress: address},
		logger,
	)

	require.ErrorContains(t, s.Start(t.Context()), address, "the port is taken")

	require.NoError(t, listener.Close())
	require.NoError(t, s.Start(t.Context()))
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+address+"/nothing", nil)
	require.NoError(t, err)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	require.NoError(t, res.Body.Close())
	assert.Equal(t, http.StatusNotFound, res.StatusCode)
	require.NoError(t, s.Shutdown(t.Context()))
	_, err = (&net.Dialer{}).DialContext(t.Context(), "tcp", address)
	require.Error(t, err)
}
