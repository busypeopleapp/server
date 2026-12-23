package realtime

import (
	"errors"
	"net/http"

	"github.com/gorilla/websocket"
	"go.uber.org/zap"

	module "busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

// HandleSocket opens the realtime WebSocket. The `ticket` query parameter
// (from POST /realtime/tickets) authenticates it, since browsers cannot
// set headers on WebSocket requests. A browser's socket must come from an
// allowed CORS origin, against pages of other sites opening it (cross-site
// WebSocket hijacking); a native app's (the ticket says so, from the
// session's client kind) may send any Origin, or none, as the ticket is
// its credential. An integration's socket (its ticket was created
// with an integration's token) may come from anywhere. Either catches up
// from the `last_event_id` query parameter, when given.
func (r *Resources) HandleSocket(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	loc := locale.Get(ctx)

	var lastEventID *types.IDV7
	if v := req.URL.Query().Get("last_event_id"); v != "" {
		id, err := types.NewIDV7(v)
		if err != nil {
			_ = resterrors.NewBadRequest(loc.Get("last_event_id must be an event id")).Send(ctx, w)
			return
		}
		lastEventID = &id
	}

	ticket, err := r.realtime.ConsumeTicket(ctx, req.URL.Query().Get("ticket"))
	if errors.Is(err, module.ErrDisabled) {
		_ = resterrors.NewNoRealtime().Send(ctx, w)
		return
	}
	if errors.Is(err, module.ErrInvalidTicket) {
		_ = resterrors.NewBadAuthentication(loc.Get("invalid or expired realtime ticket")).Send(ctx, w)
		return
	}
	if err != nil {
		r.logger.Warn("failed to read realtime ticket", zap.Error(err))
		_ = resterrors.NewServer().Send(ctx, w)
		return
	}
	if ticket.Integration != nil {
		r.serveIntegration(w, req, *ticket.Integration, lastEventID)
		return
	}
	upgrader := r.upgrader
	if ticket.Native {
		upgrader = anyOrigin(r.upgrader)
	} else if !r.origins.AllowsOrigin(req) {
		_ = resterrors.NewForbidden(loc.Get("origin is not allowed")).Send(ctx, w)
		return
	}

	conn, err := upgrader.Upgrade(w, req, nil)
	if err != nil {
		// The upgrader already answered the client.
		r.logger.Debug("failed to upgrade realtime socket", zap.Error(err))
		return
	}
	if err = r.realtime.Serve(ctx, conn, ticket.User, ticket.Session, lastEventID); err != nil {
		r.logger.Warn("failed to serve realtime socket", zap.Error(err))
		_ = conn.Close()
	}
}

// RegisterSocketRoute registers GET /realtime (the WebSocket).
func (r *Resources) RegisterSocketRoute(s *rest.Server) {
	s.AddRawRoute(ResourceID, http.MethodGet, "", r.HandleSocket)
}

// serveIntegration opens an integration's socket. Its ticket came from
// the integration's token, not from a browser's cookies or storage, so
// its origin is not checked: integrations run as services.
func (r *Resources) serveIntegration(
	w http.ResponseWriter,
	req *http.Request,
	t module.IntegrationTicket,
	lastEventID *types.IDV7,
) {
	upgrader := anyOrigin(r.upgrader)
	conn, err := upgrader.Upgrade(w, req, nil)
	if err != nil {
		r.logger.Debug("failed to upgrade an integration's realtime socket", zap.Error(err))
		return
	}
	if err = r.realtime.ServeIntegration(req.Context(), conn, t, lastEventID); err != nil {
		r.logger.Warn("failed to serve an integration's realtime socket", zap.Error(err))
		_ = conn.Close()
	}
}

// anyOrigin is the upgrader u accepting any Origin, for the sockets whose
// ticket is the only credential: native apps' and integrations'.
func anyOrigin(u websocket.Upgrader) websocket.Upgrader {
	u.CheckOrigin = func(*http.Request) bool { return true }
	return u
}
