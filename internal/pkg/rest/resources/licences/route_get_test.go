package licences_test

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/licences"
	"busypeople.tech/server/internal/pkg/rest"
	resource "busypeople.tech/server/internal/pkg/rest/resources/licences"
)

// getServer serves the route with the packages of the build.
func getServer(t testing.TB) *rest.Server {
	t.Helper()
	list, err := licences.All()
	require.NoError(t, err)
	r, err := resource.New(list)
	require.NoError(t, err)
	s := rest.New(nil, nil, nil, nil, nil, nil, nil, nil, rest.Config{}, zap.NewNop())
	r.RegisterGetRoute(s)
	return s
}

func get(t testing.TB, s *rest.Server, headers map[string]string) *http.Response {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/licences", nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec.Result()
}

func TestHandleGet(t *testing.T) {
	s := getServer(t)
	resp := get(t, s, nil) // No session.
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "application/json; charset=utf-8", resp.Header.Get("Content-Type"))
	assert.Equal(t, "public, no-cache", resp.Header.Get("Cache-Control"))
	assert.Empty(t, resp.Header.Get("Content-Encoding"))
	plain, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	var out resource.ListOutput
	require.NoError(t, json.Unmarshal(plain, &out))
	require.NoError(t, rest.Validator.Struct(out))
	want, err := licences.All()
	require.NoError(t, err)
	require.Len(t, out.Licences, len(want))
	for n, l := range out.Licences {
		assert.Equal(t, want[n], licences.Licence(l), "in the same order")
	}

	t.Run("compressed for who takes it", func(t *testing.T) {
		zipped := get(t, s, map[string]string{"Accept-Encoding": "br, gzip;q=0.8"})
		require.Equal(t, http.StatusOK, zipped.StatusCode)
		assert.Equal(t, "gzip", zipped.Header.Get("Content-Encoding"))
		assert.Equal(t, "Accept-Encoding, Origin", zipped.Header.Get("Vary"))
		assert.Equal(t, resp.Header.Get("ETag"), zipped.Header.Get("ETag"))
		t.Logf("%d bytes, %d compressed", len(plain), zipped.ContentLength)
		zr, errZip := gzip.NewReader(zipped.Body)
		require.NoError(t, errZip)
		body, errZip := io.ReadAll(zr)
		require.NoError(t, errZip)
		assert.Equal(t, plain, body)
	})

	for accept, zipped := range map[string]bool{
		"*": true, "identity": false, "gzip;q=0, *": false, "*;q=0": false, "gzip;q=x": false, "GZIP": true,
	} {
		t.Run("Accept-Encoding: "+accept, func(t *testing.T) {
			got := get(t, s, map[string]string{"Accept-Encoding": accept})
			assert.Equal(t, zipped, got.Header.Get("Content-Encoding") == "gzip")
		})
	}

	etag := resp.Header.Get("ETag")
	require.NotEmpty(t, etag)
	for name, c := range map[string]struct {
		header string
		want   int
	}{
		"the same":              {etag, http.StatusNotModified},
		"the same, strong":      {etag[2:], http.StatusNotModified},
		"among others":          {`"other", ` + etag, http.StatusNotModified},
		"any":                   {"*", http.StatusNotModified},
		"that of an older list": {`W/"old"`, http.StatusOK},
	} {
		t.Run("If-None-Match: "+name, func(t *testing.T) {
			got := get(t, s, map[string]string{"If-None-Match": c.header})
			assert.Equal(t, c.want, got.StatusCode)
			assert.Equal(t, etag, got.Header.Get("ETag"))
			if c.want == http.StatusNotModified {
				body, errRead := io.ReadAll(got.Body)
				require.NoError(t, errRead)
				assert.Empty(t, body)
			}
		})
	}
}

// An app too old for the instance still reads the licences.
func TestRegisterGetRoute(t *testing.T) {
	routes := getServer(t).Routes()
	require.Len(t, routes, 1)
	assert.True(t, routes[0].AnyAppVersion)
	assert.Zero(t, routes[0].RatelimitAnonymous, "the usual limit")
	assert.False(t, routes[0].RatelimitAnonymousDisabled)
}
