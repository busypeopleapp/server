package realtime

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetEvents returns the changes since a cursor that the caller's
// socket would replay: their own, and those of their current workspaces.
func (r *Resources) HandleGetEvents(ctx context.Context, in GetEventsInput) (route.Response, error) {
	list, err := r.workspaces.GetUserWorkspaces(ctx, in.User.ID())
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to load the user's workspaces: %w", err)
	}
	wss := make([]types.IDV7, 0, len(list))
	for _, w := range list {
		wss = append(wss, w.ID())
	}
	var from *types.IDV7
	if in.Page.Valid {
		from = &in.Page.IDV7
	}
	page, err := r.changes.List(ctx, in.User.ID(), wss, in.After, from)
	if errors.Is(err, module.ErrChangesGap) {
		return route.Response{}, resterrors.NewGone(
			locale.Get(ctx).Get("the changes since this event are no longer kept; reload everything"),
		)
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read the changes: %w", err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: getEventsOutput(page)}, nil
}

// RegisterGetEventsRoute registers GET /events.
func (r *Resources) RegisterGetEventsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/events",
		r.HandleGetEvents,
		route.WithResponse(
			http.StatusOK,
			&EventsOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Changes since the cursor"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List the changes since an event")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Returns the live changes the caller missed since an event, as the realtime socket replays them with last_event_id: their own, and those of the workspaces they are a member of now. For an app that wakes up without opening the socket. Chat events are not included: read them with GET /chats/sync. When the event is older than what the server keeps, the answer is 410: reload everything",
			),
		),
	)
}
