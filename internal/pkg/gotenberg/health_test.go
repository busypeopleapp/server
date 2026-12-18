package gotenberg_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/health"
)

func Test_Instance_CheckHealth(t *testing.T) {
	t.Run("disabled", func(t *testing.T) {
		res := withURL(t, "").CheckHealth(t.Context())
		assert.Equal(t, health.StatusGreen, res.Status)
		assert.Equal(t, false, res.Details["enabled"])
	})

	t.Run("healthy", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/health", r.URL.Path)
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		assert.Equal(t, health.StatusGreen, withURL(t, srv.URL).CheckHealth(t.Context()).Status)
	})

	t.Run("unhealthy", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		defer srv.Close()

		res := withURL(t, srv.URL).CheckHealth(t.Context())
		assert.Equal(t, health.StatusYellow, res.Status)
		assert.Equal(t, "Gotenberg is unhealthy: PDF exports fail", res.Message)
	})

	t.Run("unreachable", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		srv.Close()

		res := withURL(t, srv.URL).CheckHealth(t.Context())
		assert.Equal(t, health.StatusYellow, res.Status)
		assert.Equal(t, "Gotenberg does not answer: PDF exports fail", res.Message)
	})
}
