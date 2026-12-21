package sessions

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
)

// HandleDelete handles the session DELETE request by removing the session.
func (r *Resources) HandleDelete(ctx context.Context, in DeleteInput) (http.Header, error) {
	if !in.Session.ID.Zero() {
		if err := r.auth.DeleteSession(ctx, in.Session.ID); err != nil {
			return nil, fmt.Errorf("failed to delete session: %w", err)
		}
	}
	return nil, nil
}

//go:generate bptool inputs -in $GOFILE

// RegisterDeleteRoute registers the session DELETE route on the server.
func (r *Resources) RegisterDeleteRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s,
		ResourceID,
		http.MethodDelete,
		"",
		r.HandleDelete,
		route.WithAllowedInRestrictedSession(),
		// An app too old for the instance still signs out.
		route.WithAnyAppVersion(),
		route.WithResponse(
			http.StatusNoContent,
			nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Session deleted"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Deletes session")),
		route.WithDescription(
			loc.GetD(route.SPECS_DOC_DOMAIN, "Deletes the session associated with provided token"),
		),
	)
}
