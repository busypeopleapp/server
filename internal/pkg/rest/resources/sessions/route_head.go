package sessions

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// RegisterHeadRoute registers the session HEAD route on the server.
func (r *Resources) RegisterHeadRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s,
		ResourceID,
		http.MethodHead,
		"",
		func(ctx context.Context, _ HeadInput) (http.Header, error) {
			sess := authctx.GetSession(ctx)
			usr := authctx.GetUser(ctx)

			if sess == nil || usr == nil {
				return nil, resterrors.NewBadAuthentication()
			}

			return nil, nil
		},
		route.WithResponse(
			http.StatusNoContent,
			nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Session exists and is valid"),
		),
		route.WithResponse(
			http.StatusUnauthorized,
			resterrors.NewBadAuthentication(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "Session does not exists or is invalid"),
		),
		route.WithAllowedInRestrictedSession(),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Check session")),
		route.WithDescription(
			loc.GetD(route.SPECS_DOC_DOMAIN, "Checks if current session exists and is valid"),
		),
	)
}
