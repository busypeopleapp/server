package requestid_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/rest/middlewares/requestid"
	"busypeople.tech/server/pkg/types"
)

func TestMiddleware(t *testing.T) {
	t.Run("generates a random ID when no header is present", func(t *testing.T) {
		var gotID types.IDV7

		handler := requestid.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			gotID = requestid.Get(r.Context())
		}))

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		assert.False(t, gotID.Zero())
		assert.NotEmpty(t, rec.Header().Get(requestid.Header))
	})

	t.Run("uses the provided header value", func(t *testing.T) {
		providedID := types.NewIDV7Random()
		var gotID types.IDV7

		handler := requestid.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			gotID = requestid.Get(r.Context())
		}))

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set(requestid.Header, providedID.String())
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		assert.Equal(t, providedID, gotID)
		assert.Equal(t, providedID.String(), rec.Header().Get(requestid.Header))
	})

	t.Run("generates a new ID when header value is invalid", func(t *testing.T) {
		var gotID types.IDV7

		handler := requestid.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			gotID = requestid.Get(r.Context())
		}))

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set(requestid.Header, "not-a-valid-id")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		assert.False(t, gotID.Zero())
	})
}

func TestHas(t *testing.T) {
	t.Run("returns false when no ID in context", func(t *testing.T) {
		assert.False(t, requestid.Has(t.Context()))
	})

	t.Run("returns true when ID is in context", func(t *testing.T) {
		var has bool

		handler := requestid.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			has = requestid.Has(r.Context())
		}))

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		handler.ServeHTTP(httptest.NewRecorder(), req)

		assert.True(t, has)
	})
}

func TestGet(t *testing.T) {
	t.Run("returns a random ID when no ID in context", func(t *testing.T) {
		id := requestid.Get(t.Context())
		assert.False(t, id.Zero())
	})

	t.Run("returns the ID from context", func(t *testing.T) {
		providedID := types.NewIDV7Random()
		var gotID types.IDV7

		handler := requestid.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			gotID = requestid.Get(r.Context())
		}))

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set(requestid.Header, providedID.String())
		handler.ServeHTTP(httptest.NewRecorder(), req)

		assert.Equal(t, providedID, gotID)
	})

	t.Run("zeroIfMissing returns zero IDV7 when no ID in context", func(t *testing.T) {
		id := requestid.Get(t.Context(), true)
		assert.True(t, id.Zero())
	})

	t.Run("zeroIfMissing false returns random ID when no ID in context", func(t *testing.T) {
		id := requestid.Get(t.Context(), false)
		assert.False(t, id.Zero())
	})

	t.Run("zeroIfMissing still returns ID when present in context", func(t *testing.T) {
		providedID := types.NewIDV7Random()
		var gotID types.IDV7

		handler := requestid.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			gotID = requestid.Get(r.Context(), true)
		}))

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set(requestid.Header, providedID.String())
		handler.ServeHTTP(httptest.NewRecorder(), req)

		assert.Equal(t, providedID, gotID)
	})
}
