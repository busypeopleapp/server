package sessions

import (
	"context"
	"errors"
	"net/http"

	authPkg "busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePatch names the caller's current session, or clears its name, and
// answers like GET /sessions. The user's sockets get a sessions.changed
// frame.
func (r *Resources) HandlePatch(ctx context.Context, in PatchInput) (route.Response, error) {
	sess, err := r.auth.RenameSession(ctx, in.Session.ID, in.Name)
	if errors.Is(err, authPkg.ErrSessionNotFound) {
		return route.Response{}, resterrors.NewBadAuthentication()
	}
	if err != nil {
		return route.Response{}, err
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response: GetOutput{
			User:    getUserOutput(in.User),
			Session: getSessionOutput(*sess, authctx.GetToken(ctx), r.methodName(ctx, sess.Method)),
		},
	}, nil
}

// RegisterPatchRoute registers PATCH /sessions.
func (r *Resources) RegisterPatchRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPatch, "", r.HandlePatch,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusOK,
			&GetOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Session and user information"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Name my session")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Names the caller's current session, to tell it apart in the sessions list (GET /users/me/sessions); an empty or null name clears it. Answers like GET /sessions. The sockets of the user get a sessions.changed frame.",
		)),
	)
}
