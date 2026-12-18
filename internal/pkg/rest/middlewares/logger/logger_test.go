package logger_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"busypeople.tech/server/internal/pkg/rest/middlewares/logger"
	"busypeople.tech/server/internal/pkg/rest/middlewares/remoteaddr"
	"busypeople.tech/server/internal/pkg/rest/middlewares/requestid"
	"busypeople.tech/server/pkg/types"
)

func TestMiddleware_InjectsLoggerFields(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)
	base := zap.New(core)

	rid := types.NewIDV7Random()

	router := mux.NewRouter()
	router.Use(remoteaddr.New(nil, "", nil).Middleware)
	router.Use(requestid.Middleware)
	router.Use(logger.Middleware)
	router.HandleFunc("/test", func(_ http.ResponseWriter, r *http.Request) {
		l := logger.Get(r.Context(), base)
		l.Info("hello")
	}).Methods(http.MethodGet)

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set(requestid.Header, rid.String())
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	require.Equal(t, 1, logs.Len())
	fields := logs.All()[0].ContextMap()
	assert.Equal(t, rid.String(), fields["request-id"])
	assert.Equal(t, "/test", fields["request-path"])
	assert.NotEmpty(t, fields["remote-address"])
}

func TestMiddleware_PathFromRouteTemplate(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)
	base := zap.New(core)

	router := mux.NewRouter()
	router.Use(remoteaddr.New(nil, "", nil).Middleware)
	router.Use(logger.Middleware)
	router.HandleFunc("/users/{id}", func(_ http.ResponseWriter, r *http.Request) {
		l := logger.Get(r.Context(), base)
		l.Info("hello")
	}).Methods(http.MethodGet)

	req := httptest.NewRequest(http.MethodGet, "/users/123", nil)
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	require.Equal(t, 1, logs.Len())
	fields := logs.All()[0].ContextMap()
	assert.Equal(t, "/users/{id}", fields["request-path"])
	_ = rec
}

func TestGet_WithoutMiddleware_ReturnsBaseLogger(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)
	base := zap.New(core)

	l := logger.Get(t.Context(), base)
	l.Info("no middleware")

	require.Equal(t, 1, logs.Len())
	fields := logs.All()[0].ContextMap()
	assert.Empty(t, fields["request-id"])
	assert.Empty(t, fields["request-path"])
}
