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

// HandleGet handles the session GET request by returning session and user information.
func (r *Resources) HandleGet(ctx context.Context, _ GetInput) (route.Response, error) {
	tok := authctx.GetToken(ctx)
	sess := authctx.GetSession(ctx)
	usr := authctx.GetUser(ctx)

	if tok == "" || sess == nil || usr == nil {
		return route.Response{}, resterrors.NewBadAuthentication()
	}

	return route.Response{
		StatusCode: http.StatusOK,
		Response: GetOutput{
			User:    getUserOutput(usr),
			Session: getSessionOutput(*sess, tok, r.methodName(ctx, sess.Method)),
		},
	}, nil
}

//go:generate bptool inputs -in $GOFILE

// RegisterGetRoute registers the session GET route on the server.
func (r *Resources) RegisterGetRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"",
		r.HandleGet,
		route.WithAllowedInRestrictedSession(),
		route.WithResponse(
			http.StatusOK,
			&PostOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Session and user information"),
		),
		route.WithResponse(
			http.StatusUnauthorized,
			resterrors.NewBadAuthentication(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "Session does not exists or is invalid"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get session information")),
		route.WithDescription(
			loc.GetD(route.SPECS_DOC_DOMAIN, "Get session and user information from authentication"),
		),
	)
}
