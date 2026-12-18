package rest_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/testhelpers"
)

func Test_Instrument(t *testing.T) {
	router := mux.NewRouter()
	router.Use(rest.RouteMiddleware(map[string]rest.RouteLabels{
		"things-get":    {Resource: "things", Custom: "N/A"},
		"things-custom": {Resource: "things", Custom: "special_things"},
	}))
	router.HandleFunc("/things/{id}", func(w http.ResponseWriter, _ *http.Request) {
		assert.InDelta(t, 1, testhelpers.MetricValue(t, "bp_rest_requests_in_flight", nil), 0)
		w.WriteHeader(http.StatusTeapot)
	}).Methods(http.MethodGet).Name("things-get")
	router.HandleFunc("/special", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}).Methods(http.MethodGet).Name("things-custom")
	handler := rest.Instrument(router)

	serve := func(method, path string) int {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, path, nil))
		return rec.Code
	}

	t.Run("counts by resource, not by path", func(t *testing.T) {
		count := testhelpers.WatchMetric(t, "bp_rest_requests_total",
			"method", "GET", "resource", "things", "status", "418", "custom", "N/A")
		duration := testhelpers.WatchMetric(t, "bp_rest_requests_duration_seconds",
			"method", "GET", "resource", "things", "custom", "N/A")
		assert.Equal(t, http.StatusTeapot, serve(http.MethodGet, "/things/42"))
		count(1)
		duration(1)
		assert.InDelta(t, 0, testhelpers.MetricValue(t, "bp_rest_requests_in_flight", nil), 0)
	})

	t.Run("a route with a custom name", func(t *testing.T) {
		count := testhelpers.WatchMetric(t, "bp_rest_requests_total",
			"method", "GET", "resource", "things", "status", "200", "custom", "special_things")
		assert.Equal(t, http.StatusOK, serve(http.MethodGet, "/special"))
		count(1)
	})

	t.Run("unknown routes are unmatched", func(t *testing.T) {
		count := testhelpers.WatchMetric(t, "bp_rest_requests_total",
			"method", "GET", "resource", "unmatched", "status", "404", "custom", "N/A")
		assert.Equal(t, http.StatusNotFound, serve(http.MethodGet, "/nowhere"))
		count(1)
	})

	t.Run("made up methods are other", func(t *testing.T) {
		count := testhelpers.WatchMetric(t, "bp_rest_requests_total",
			"method", "other", "resource", "unmatched", "status", "404", "custom", "N/A")
		serve("BREW", "/nowhere")
		count(1)
	})

	t.Run("a panic counts as a 500 and goes on", func(t *testing.T) {
		r := mux.NewRouter()
		r.HandleFunc("/boom", func(http.ResponseWriter, *http.Request) { panic("boom") })
		count := testhelpers.WatchMetric(t, "bp_rest_requests_total",
			"method", "GET", "resource", "unmatched", "status", "500", "custom", "N/A")
		inFlight := testhelpers.MetricValue(t, "bp_rest_requests_in_flight", nil)
		assert.PanicsWithValue(t, "boom", func() {
			rest.Instrument(r).ServeHTTP(httptest.NewRecorder(),
				httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/boom", nil))
		})
		count(1)
		assert.InDelta(t, inFlight, testhelpers.MetricValue(t, "bp_rest_requests_in_flight", nil), 0)
	})

	t.Run("an aborted handler counts as a 499", func(t *testing.T) {
		r := mux.NewRouter()
		r.HandleFunc("/abort", func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })
		count := testhelpers.WatchMetric(t, "bp_rest_requests_total",
			"method", "GET", "resource", "unmatched", "status", "499", "custom", "N/A")
		assert.Panics(t, func() {
			rest.Instrument(r).ServeHTTP(httptest.NewRecorder(),
				httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/abort", nil))
		})
		count(1)
	})

	t.Run("a WebSocket is counted when upgraded, once", func(t *testing.T) {
		upgraded := make(chan struct{})
		release := make(chan struct{})
		router.HandleFunc("/socket", func(w http.ResponseWriter, _ *http.Request) {
			conn, _, err := http.NewResponseController(w).Hijack()
			if !assert.NoError(t, err) {
				return
			}
			defer conn.Close()
			close(upgraded)
			<-release
		}).Methods(http.MethodGet).Name("things-get")
		server := httptest.NewServer(handler)
		defer server.Close()

		count := testhelpers.WatchMetric(t, "bp_rest_requests_total",
			"method", "GET", "resource", "things", "status", "101", "custom", "N/A")
		inFlight := testhelpers.MetricValue(t, "bp_rest_requests_in_flight", nil)
		done := make(chan struct{})
		go func() {
			defer close(done)
			resp, err := http.Get(server.URL + "/socket")
			if err == nil {
				resp.Body.Close()
			}
		}()
		<-upgraded
		count(1)
		assert.InDelta(t, inFlight, testhelpers.MetricValue(t, "bp_rest_requests_in_flight", nil), 0)
		close(release)
		<-done
		count(1)
	})
}
