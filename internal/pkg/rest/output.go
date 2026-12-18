package rest

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/go-http-utils/headers"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest/resterrors"
)

// JSON outputs a JSON response to writer.
func (s *Server) JSON(ctx context.Context, w http.ResponseWriter, statusCode int, data any) {
	b, err := json.Marshal(data)
	if err != nil {
		s.SendError(ctx, w, resterrors.NewServer())
		return
	}
	w.Header().Set(headers.ContentType, "application/json; charset=utf-8")
	w.WriteHeader(statusCode)
	sent, err := w.Write(b)
	if err != nil {
		s.logger.Warn("failed to write to writer", zap.Error(err))
		return
	}
	if len(b) > sent {
		s.logger.Warn("partial response sent", zap.Int("expected", len(b)), zap.Int("sent", sent))
		return
	}
}

// SendError sends an error to writer.
func (s *Server) SendError(ctx context.Context, w http.ResponseWriter, err *resterrors.Error) {
	if err := err.Send(ctx, w); err != nil {
		s.logger.Warn("failed to send error", zap.Error(err))
	}
}
