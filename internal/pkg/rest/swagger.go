package rest

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"path/filepath"

	"github.com/go-http-utils/headers"
	"github.com/gorilla/mux"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/thirdparty"
)

func (s *Server) swaggerHandler(w http.ResponseWriter, r *http.Request) {
	if !s.specsEnabled.Load() || !s.swaggerEnabled.Load() {
		http.NotFound(w, r)
		return
	}
	file, ok := mux.Vars(r)["file"]
	if !ok || file == "" {
		file = "index.html"
	}
	f, err := thirdparty.Swagger.Open("swagger/" + file)
	if errors.Is(err, fs.ErrNotExist) {
		// Only the files the page loads are embedded: a source map asked by
		// the browser's tools is not there.
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.logger.Warn("failed to open embed swagger", zap.Error(err))
		s.SendError(r.Context(), w, resterrors.NewServer())
		return
	}
	defer f.Close()

	switch filepath.Ext(file) {
	case ".html":
		w.Header().Set(headers.ContentType, "text/html")
	case ".js":
		w.Header().Set(headers.ContentType, "application/javascript")
		if file == "swagger-initializer.js" {
			var b []byte
			b, err = io.ReadAll(f)
			if err != nil {
				s.logger.Warn("failed to send response", zap.Error(err))
				s.SendError(r.Context(), w, resterrors.NewServer())
				return
			}
			_, err = w.Write(
				bytes.ReplaceAll(b, []byte("{{specs}}"), fmt.Appendf(nil, "%s/specs", s.config.PublicURL)),
			)
			if err != nil {
				s.logger.Warn("failed to send response", zap.Error(err))
				s.SendError(r.Context(), w, resterrors.NewServer())
				return
			}
			return
		}
	case ".css":
		w.Header().Set(headers.ContentType, "text/css")
	case ".png":
		w.Header().Set(headers.ContentType, "image/png")
	default:
		w.Header().Set(headers.ContentType, "application/octet-stream")
	}

	_, err = io.Copy(w, f)
	if err != nil {
		s.logger.Warn("failed to send response", zap.Error(err))
		s.SendError(r.Context(), w, resterrors.NewServer())
		return
	}
}
