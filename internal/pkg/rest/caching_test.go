package rest_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

const immutable = "private, max-age=31536000, immutable"

func Test_Server_CacheControl(t *testing.T) {
	s := rest.New(nil, nil, nil, nil, nil, nil, nil, nil, rest.Config{}, zap.NewNop())
	add := func(resource, path string, resp route.Response, err error) {
		rest.AddRoute(s, resource, http.MethodGet, path,
			func(context.Context, specsAnonInput) (route.Response, error) { return resp, err })
		s.RegisterInputParser("/"+resource+path, http.MethodGet,
			func(*http.Request, bool) (any, error) { return specsAnonInput{}, nil })
	}
	cached := http.Header{"Cache-Control": {immutable}}
	ok := route.Response{Response: &specsOutput{Name: "ok"}}

	add("items", "/plain", ok, nil)
	add("items", "/gone", route.Response{}, resterrors.NewGone())
	add("items", "/missing", route.Response{}, resterrors.NewNotFound())
	add("items", "/broken", route.Response{}, errors.New("boom"))
	add("items", "/cached", route.Response{Headers: cached, Response: ok.Response}, nil)
	add("items", "/not-modified", route.Response{StatusCode: http.StatusNotModified, Headers: cached}, nil)
	add("items", "/file", route.Response{Headers: cached, Body: io.NopCloser(strings.NewReader("x"))}, nil)
	// The answer cannot be encoded once its headers are set.
	add("items", "/cached-broken", route.Response{Headers: cached, Response: map[string]any{"f": func() {}}}, nil)
	s.AddRawRoute("items", http.MethodGet, "/raw", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", immutable)
		http.NotFound(w, r)
	})
	s.AddRawPrefix("/protocol", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "gone", http.StatusGone)
	}))

	add("secrets", "/before", ok, nil)
	s.NoStore("secrets")
	add("secrets", "/after", ok, nil)
	add("secrets", "/gone", route.Response{}, resterrors.NewGone())
	s.AddRawRoute("secrets", http.MethodGet, "/raw", func(http.ResponseWriter, *http.Request) {})

	for path, want := range map[string]struct {
		status int
		policy []string
	}{
		"/items/plain":         {http.StatusOK, nil},
		"/items/gone":          {http.StatusGone, []string{"no-store"}},
		"/items/missing":       {http.StatusNotFound, []string{"no-store"}},
		"/items/broken":        {http.StatusInternalServerError, []string{"no-store"}},
		"/items/cached":        {http.StatusOK, []string{immutable}},
		"/items/not-modified":  {http.StatusNotModified, []string{immutable}},
		"/items/file":          {http.StatusOK, []string{immutable}},
		"/items/cached-broken": {http.StatusInternalServerError, []string{"no-store"}},
		"/items/raw":           {http.StatusNotFound, []string{"no-store"}},
		"/protocol/x":          {http.StatusGone, []string{"no-store"}},
		"/nowhere":             {http.StatusNotFound, []string{"no-store"}},
		"/specs":               {http.StatusNotFound, []string{"no-store"}},
		"/secrets/before":      {http.StatusOK, []string{"private, no-store"}},
		"/secrets/after":       {http.StatusOK, []string{"private, no-store"}},
		"/secrets/raw":         {http.StatusOK, []string{"private, no-store"}},
		"/secrets/gone":        {http.StatusGone, []string{"no-store"}},
	} {
		t.Run(path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			s.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
			assert.Equal(t, want.status, rec.Code)
			assert.Equal(t, want.policy, rec.Header().Values("Cache-Control"))
		})
	}

	t.Run("a method the route does not take", func(t *testing.T) {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodDelete, "/items/plain", nil))
		assert.Equal(t, http.StatusMethodNotAllowed, rec.Code)
		assert.Equal(t, []string{"no-store"}, rec.Header().Values("Cache-Control"))
	})

	t.Run("an integration refused", func(t *testing.T) {
		ctx := integrations.WithAccess(t.Context(), integrations.Access{Workspace: types.NewIDV7Random()})
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/secrets/raw", nil))
		assert.Equal(t, http.StatusForbidden, rec.Code)
		assert.Equal(t, []string{"no-store"}, rec.Header().Values("Cache-Control"))
	})
}

func Test_Server_Handler_Writer(t *testing.T) {
	s := rest.New(nil, nil, nil, nil, nil, nil, nil, nil, rest.Config{}, zap.NewNop())
	s.AddRawPrefix("/stream", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("x"))
		f, ok := w.(http.Flusher)
		if assert.True(t, ok) {
			f.Flush()
		}
	}))
	// As the WebSocket library takes the connection over.
	s.AddRawPrefix("/socket", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		h, ok := w.(http.Hijacker)
		if !assert.True(t, ok) {
			return
		}
		conn, _, err := h.Hijack()
		if !assert.NoError(t, err) {
			return
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("HTTP/1.1 204 No Content\r\n\r\n"))
	}))

	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/stream", nil))
	assert.True(t, rec.Flushed)

	server := httptest.NewServer(s.Handler())
	defer server.Close()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/socket", nil)
	require.NoError(t, err)
	resp, err := server.Client().Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusNoContent, resp.StatusCode)
}
