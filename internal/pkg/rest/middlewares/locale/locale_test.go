package locale_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
)

func newMiddleware() *locale.Middleware {
	return locale.New(zap.NewNop())
}

func TestMiddleware_SetsLocaleFromHeader(t *testing.T) {
	tests := []struct {
		name           string
		header         string
		expectedLocale repository.Locale
	}{
		{"exact en_US", "en_US", repository.LocaleEnUS},
		{"exact fr_FR", "fr_FR", repository.LocaleFrFR},
		{"case insensitive", "FR_FR", repository.LocaleFrFR},
		{"case insensitive lowercase", "fr_fr", repository.LocaleFrFR},
		{"unknown locale falls back to default", "de_DE", repository.LocaleEnUS},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newMiddleware()

			var gotLocale repository.Locale
			handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				gotLocale = locale.GetID(r.Context())
			}))

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set(locale.Header, tt.header)
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			assert.Equal(t, tt.expectedLocale, gotLocale)
			assert.Equal(t, string(tt.expectedLocale), rec.Header().Get(locale.Header))
		})
	}
}

func TestMiddleware_NoHeader_FallsBackToAcceptLanguage(t *testing.T) {
	tests := []struct {
		name           string
		acceptLang     string
		expectedLocale repository.Locale
	}{
		{"french exact", "fr-FR", repository.LocaleFrFR},
		{"french language only", "fr", repository.LocaleFrFR},
		{"english exact", "en-US", repository.LocaleEnUS},
		{"french preferred over english", "fr-FR;q=0.9,en-US;q=0.8", repository.LocaleFrFR},
		{"english preferred over french", "en-US;q=0.9,fr-FR;q=0.8", repository.LocaleEnUS},
		{"wildcard only", "*", repository.LocaleEnUS},
		{"no accept-language", "", repository.LocaleEnUS},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newMiddleware()

			var gotLocale repository.Locale
			handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				gotLocale = locale.GetID(r.Context())
			}))

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tt.acceptLang != "" {
				req.Header.Set("Accept-Language", tt.acceptLang)
			}
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			assert.Equal(t, tt.expectedLocale, gotLocale)
			assert.Equal(t, string(tt.expectedLocale), rec.Header().Get(locale.Header))
		})
	}
}

func TestMiddleware_XHeaderTakesPrecedenceOverAcceptLanguage(t *testing.T) {
	m := newMiddleware()

	var gotLocale repository.Locale
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		gotLocale = locale.GetID(r.Context())
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(locale.Header, "fr_FR")
	req.Header.Set("Accept-Language", "en-US")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	assert.Equal(t, repository.LocaleFrFR, gotLocale)
}

func TestMiddleware_CallsNextHandler(t *testing.T) {
	m := newMiddleware()

	called := false
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	require.True(t, called)
}

func TestMiddleware_SetsResponseHeader(t *testing.T) {
	m := newMiddleware()

	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	assert.NotEmpty(t, rec.Header().Get(locale.Header))
}

func TestGetID_DefaultsToEnUS(t *testing.T) {
	assert.Equal(t, repository.LocaleEnUS, locale.GetID(t.Context()))
}

func TestGet_ReturnsLocaleObject(t *testing.T) {
	m := newMiddleware()

	var loc string
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		l := locale.Get(r.Context())
		loc = l.Get("test")
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(locale.Header, "en_US")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	assert.Equal(t, "test", loc)
}

func TestGet_EmptyContext_ReturnsDefaultLocale(t *testing.T) {
	l := locale.Get(t.Context())
	assert.NotNil(t, l)
}

func TestMiddleware_AcceptLanguage_MalformedQValue(t *testing.T) {
	m := newMiddleware()

	var gotLocale repository.Locale
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		gotLocale = locale.GetID(r.Context())
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Accept-Language", "fr;q=notanumber,en-US;q=0.9")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	// fr has malformed q, defaults to 1.0 so fr should win
	assert.Equal(t, repository.LocaleFrFR, gotLocale)
	_ = rec
}

func TestMiddleware_AcceptLanguage_EmptyParts(t *testing.T) {
	m := newMiddleware()

	var gotLocale repository.Locale
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		gotLocale = locale.GetID(r.Context())
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Accept-Language", ",,fr,,")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	assert.Equal(t, repository.LocaleFrFR, gotLocale)
	_ = rec
}

func TestWithID(t *testing.T) {
	ctx := locale.WithID(t.Context(), repository.LocaleFrFR)
	assert.Equal(t, repository.LocaleFrFR, locale.GetID(ctx))
	assert.Equal(t, repository.LocaleEnUS, locale.GetID(t.Context()))
}
