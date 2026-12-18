// Package logger holds the request logger middleware.
package logger

import (
	"context"
	"net/http"

	"github.com/gorilla/mux"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest/middlewares/remoteaddr"
	"busypeople.tech/server/internal/pkg/rest/middlewares/requestid"
)

var (
	ctxValue = ctxValueKey("logger")
)

type ctxValueKey string

// Middleware injects request-scoped logger fields into the context.
var Middleware = func(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		fields := []zap.Field{
			zap.String("request-id", requestid.Get(ctx).String()),
			zap.String("request-path", getPath(r)),
			zap.String("remote-address", remoteaddr.Get(r.Context()).IP.String()),
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxValue, fields)))
	})
}

// Get returns the request logger for a given context from a logger.
func Get(ctx context.Context, baseLogger *zap.Logger) *zap.Logger {
	fields, ok := ctx.Value(ctxValue).([]zap.Field)
	if ok {
		return baseLogger.With(fields...)
	}
	return baseLogger
}

func getPath(r *http.Request) string {
	t, err := mux.CurrentRoute(r).GetPathTemplate()
	if err != nil {
		return ""
	}
	return t
}
