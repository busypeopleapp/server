package auth

import (
	"net/http"
	"strings"

	"github.com/go-http-utils/headers"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest/resterrors"
)

func (c *Middleware) getTokenFromBearer(w http.ResponseWriter, r *http.Request) (string, bool) {
	authHeader := r.Header.Get(headers.Authorization)
	if authHeader == "" {
		return "", true
	}
	parts := strings.SplitN(authHeader, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "bearer") {
		err := resterrors.NewInvalidRequest("invalid auth header or scheme not supported").
			Send(r.Context(), w)
		if err != nil {
			c.logger.Warn("failed to send error", zap.Error(err))
		}
		return "", false
	}
	return strings.TrimSpace(parts[1]), true
}
