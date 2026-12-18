package exporter_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"busypeople.tech/server/internal/pkg/metrics/example"
	"busypeople.tech/server/internal/pkg/metrics/exporter"
	"busypeople.tech/server/internal/pkg/settings"
	exporterMocks "busypeople.tech/server/testhelpers/mocks/internals/metrics/exporter"
)

// values are metrics settings, by key.
type values map[settings.Key]any

// getInstance is a metrics server of `role` reading `v` as its settings.
func getInstance(t *testing.T, role exporter.Role, v values) *exporter.Instance {
	t.Helper()
	i, _ := getObservedInstance(t, role, v)
	return i
}

// getObservedInstance is a metrics server of `role` reading `v` as its
// settings, and what it logs.
func getObservedInstance(t *testing.T, role exporter.Role, v values) (*exporter.Instance, *observer.ObservedLogs) {
	t.Helper()
	core, logs := observer.New(zap.InfoLevel)
	s := exporterMocks.NewSettings(t)
	s.On("GetBool", mock.Anything, exporter.SettingsCategory, mock.Anything, mock.Anything).
		Return(func(_ context.Context, _, key settings.Key, _ ...bool) (bool, error) {
			b, _ := v[key].(bool)
			return b, nil
		}).Maybe()
	s.On("GetString", mock.Anything, exporter.SettingsCategory, mock.Anything, mock.Anything).
		Return(func(_ context.Context, _, key settings.Key, _ ...bool) (string, error) {
			str, _ := v[key].(string)
			return str, nil
		}).Maybe()
	i := exporter.New(s, exporterMocks.NewBroker(t), role, zap.New(core))
	t.Cleanup(func() { i.Stop(t.Context()) })
	return i, logs
}

// get reads the metrics from `remote`, with a token.
func get(t *testing.T, i *exporter.Instance, path, remote, token string) *http.Response {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	r.RemoteAddr = remote
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	i.ServeHTTP(w, r)
	return w.Result()
}

func TestServer(t *testing.T) {
	example.RequestsInFlight.Set(2)

	t.Run("off: no listener, said once", func(t *testing.T) {
		i, logs := getObservedInstance(t, exporter.RoleServer, values{exporter.SettingServerListen: "127.0.0.1:0"})
		require.NoError(t, i.Reload(t.Context()))
		require.NoError(t, i.Reload(t.Context()))
		assert.Empty(t, i.Addr())
		assert.Equal(t, 1, logs.FilterMessage("not serving metrics: metrics disabled").Len())
	})

	t.Run("on: a server of its own, then moved and stopped as the settings change", func(t *testing.T) {
		v := values{exporter.SettingEnabled: true, exporter.SettingServerListen: "127.0.0.1:0",
			exporter.SettingPrefix: "toto"}
		i, logs := getObservedInstance(t, exporter.RoleServer, v)
		require.NoError(t, i.Reload(t.Context()))
		addr := i.Addr()
		require.NotEmpty(t, addr)

		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+i.Addr()+exporter.Path, nil)
		require.NoError(t, err)
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		body, err := io.ReadAll(res.Body)
		require.NoError(t, res.Body.Close())
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, res.StatusCode)
		assert.Contains(t, string(body), "toto_bp_example_requests_in_flight 2")
		assert.Contains(t, string(body), "\ngo_goroutines ")

		v[exporter.SettingEnabled] = false
		require.NoError(t, i.Reload(t.Context()))
		assert.Empty(t, i.Addr())
		stopped := logs.FilterMessage("stopped serving metrics").All()
		require.Len(t, stopped, 1)
		assert.Equal(t, addr, stopped[0].ContextMap()["address"])
		assert.Equal(t, 1, logs.FilterMessage("not serving metrics: metrics disabled").Len())
	})

	t.Run("the SFU reads its own address, none here", func(t *testing.T) {
		i := getInstance(t, exporter.RoleSFU, values{exporter.SettingEnabled: true,
			exporter.SettingServerListen: "127.0.0.1:0"})
		require.NoError(t, i.Reload(t.Context()))
		assert.Empty(t, i.Addr())
	})

	t.Run("an address that cannot listen leaves the binary running", func(t *testing.T) {
		i := getInstance(t, exporter.RoleServer, values{exporter.SettingEnabled: true,
			exporter.SettingServerListen: "256.0.0.1:9100"})
		require.NoError(t, i.Reload(t.Context()))
		assert.Empty(t, i.Addr())
	})
}

func TestAccess(t *testing.T) {
	i := getInstance(t, exporter.RoleServer, values{
		exporter.SettingAllowedIPs: "10.0.0.0/8, 192.168.1.7, ::1", exporter.SettingToken: "a-long-enough-token",
	})
	require.NoError(t, i.Reload(t.Context()))

	assert.Equal(t, http.StatusOK, get(t, i, "/metrics", "10.1.2.3:4567", "a-long-enough-token").StatusCode)
	assert.Equal(t, http.StatusOK, get(t, i, "/metrics", "[::1]:4567", "a-long-enough-token").StatusCode)
	assert.Equal(t, http.StatusForbidden, get(t, i, "/metrics", "192.168.1.8:4567", "a-long-enough-token").StatusCode)
	res := get(t, i, "/metrics", "192.168.1.7:4567", "wrong")
	assert.Equal(t, http.StatusUnauthorized, res.StatusCode)
	assert.Contains(t, res.Header.Get("WWW-Authenticate"), "Bearer")
	assert.Equal(t, http.StatusNotFound, get(t, i, "/other", "10.1.2.3:4567", "a-long-enough-token").StatusCode)

	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/metrics", nil)
	r.RemoteAddr = "10.1.2.3:4567"
	w := httptest.NewRecorder()
	i.ServeHTTP(w, r)
	assert.Equal(t, http.StatusMethodNotAllowed, w.Code)

	t.Run("a forwarded address is not trusted", func(t *testing.T) {
		forwarded := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil)
		forwarded.RemoteAddr = "203.0.113.9:4567"
		forwarded.Header.Set("X-Forwarded-For", "10.1.2.3")
		forwarded.Header.Set("Authorization", "Bearer a-long-enough-token")
		rec := httptest.NewRecorder()
		i.ServeHTTP(rec, forwarded)
		assert.Equal(t, http.StatusForbidden, rec.Code)
	})
}

func TestParseAllowedIPs(t *testing.T) {
	list, err := exporter.ParseAllowedIPs(" 10.0.0.0/8 , 192.168.1.7,,fd00::/8 ")
	require.NoError(t, err)
	assert.Len(t, list, 3)
	for _, bad := range []string{"10.0.0.0/33", "example.com", "1.2.3"} {
		_, err = exporter.ParseAllowedIPs(bad)
		assert.Error(t, err, bad)
	}
}
