// Package caldav serves the members' calendars to calendar apps over
// CalDAV (RFC 4791), read-only, with sync (RFC 6578). See README.md.
package caldav

import (
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/rest"
)

const (
	// Path is where the API server serves CalDAV.
	Path = "/dav"
	// WellKnownPath redirects calendar apps to [Path] (RFC 6764).
	WellKnownPath = "/.well-known/caldav"
)

// Module is the fx module of the CalDAV server.
var Module = fx.Module("caldav",
	fx.Provide(fx.Annotate(New, fx.From(new(*calendars.Instance)))),
	fx.Invoke(register),
)

// Handler serves CalDAV.
type Handler struct {
	calendars Calendars
	logger    *zap.Logger
}

// New creates the CalDAV server. Bridged (fx.From) params come first so
// the annotation maps them positionally.
func New(c Calendars, logger *zap.Logger) *Handler {
	return &Handler{calendars: c, logger: log.ComponentLogger(logger, "caldav")}
}

// register serves CalDAV from the API server, outside its REST pipeline:
// CalDAV clients sign in with Basic credentials and send their own
// OPTIONS.
func register(h *Handler, server *rest.Server) {
	server.AddRawPrefix(Path, h)
	server.AddRawPrefix(WellKnownPath, h)
}
