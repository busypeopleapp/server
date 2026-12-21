package sessions

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	authPkg "busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/signin"
)

// HandleRefreshGet handles session refresh requests.
// A session opened with a workspace's identity provider is checked there
// again: one the provider or the workspace no longer lets in is ended. An
// app's X-BusyPeople-Device renames the session's device.
func (r *Resources) HandleRefreshGet(ctx context.Context, in RefreshGetInput) (route.Response, error) {
	err := r.signin.CheckSession(ctx, in.Session.User, in.Session.Workspace, in.Session.Method)
	if errors.Is(err, signin.ErrSessionRevoked) {
		if errDelete := r.auth.DeleteSession(ctx, in.Session.ID); errDelete != nil {
			return route.Response{}, fmt.Errorf("failed to end a revoked session: %w", errDelete)
		}
		return route.Response{}, resterrors.NewSignInMethodRevoked().WithMethod(in.Session.Method)
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to check the session at its identity provider: %w", err)
	}
	sess, token, err := r.auth.RefreshSession(ctx, &in.Session, authPkg.ParseDeviceName(in.Device))

	if err != nil {
		return route.Response{}, fmt.Errorf("failed to update session: %w", err)
	}

	return route.Response{
		StatusCode: http.StatusCreated,
		Response: PostOutput{
			User:    new(getUserOutput(in.User)),
			Session: new(getSessionOutput(*sess, token, r.methodName(ctx, sess.Method))),
		},
	}, nil
}

//go:generate bptool inputs -in $GOFILE

// RegisterRefreshGetRoute registers the GET /refresh route.
func (r *Resources) RegisterRefreshGetRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/refresh",
		r.HandleRefreshGet,
		route.WithAllowedInRestrictedSession(),
		route.WithResponse(
			http.StatusOK,
			&PostOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Refreshed session information"),
		),
		route.WithResponse(
			http.StatusUnauthorized,
			resterrors.NewSignInMethodRevoked(),
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Expired, invalid or missing session (BadAuthentication), a session that was signed out, its reason in data.end_reason (SessionEnded), or one the workspace's identity provider no longer lets in, now ended (SignInMethodRevoked)",
			),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Refreshes a session")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Refreshes session by extending its expiration time. A session opened with a workspace's identity provider is checked there again first, with its refresh token: one the provider or the workspace no longer lets in is ended",
			),
		),
	)
}
