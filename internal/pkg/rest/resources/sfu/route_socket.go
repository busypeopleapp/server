package sfu

import (
	"net/http"

	"busypeople.tech/server/internal/pkg/rest"
)

// HandleSocket opens an SFU signaling socket. The room token comes in the
// socket's join frame, so the route itself needs no authentication (see
// cmd/sfu/README.md).
func (r *Resources) HandleSocket(w http.ResponseWriter, req *http.Request) {
	r.sfu.Handler().ServeHTTP(w, req)
}

// RegisterSocketRoute registers GET /sfu (the WebSocket).
func (r *Resources) RegisterSocketRoute(s *rest.Server) {
	s.AddRawRoute(ResourceID, http.MethodGet, "", r.HandleSocket)
}
