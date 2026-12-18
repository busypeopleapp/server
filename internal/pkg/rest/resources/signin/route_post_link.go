package signin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	signinPkg "busypeople.tech/server/internal/pkg/signin"
)

//go:generate bptool inputs -in $GOFILE

// HandlePostLink returns a one-time start URL for the signed-in user, to
// link an identity at a provider or confirm it is them: the browser
// navigates there, which carries no bearer token. Linking adds a way to
// sign in, and needs a recent sign-in.
func (r *Resources) HandlePostLink(ctx context.Context, in PostLinkInput) (route.Response, error) {
	return r.link(ctx, in.AuthenticatedWorkspaceUser, in.Provider, in.Intent, in.Return)
}

// HandlePostSSOLink is HandlePostLink at one of the workspace's identity
// providers.
func (r *Resources) HandlePostSSOLink(ctx context.Context, in PostSSOLinkInput) (route.Response, error) {
	method, err := r.signin.ConnectionMethodOf(ctx, in.Connection)
	if errors.Is(err, signinPkg.ErrNotAllowed) {
		return route.Response{}, resterrors.NewForbidden(
			locale.Get(ctx).Get("this workspace does not offer this provider"),
		)
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read the identity provider: %w", err)
	}
	return r.link(ctx, in.AuthenticatedWorkspaceUser, method, in.Intent, in.Return)
}

// RegisterPostLinkRoute registers POST /auth/{provider}/link and POST
// /auth/sso/{connection}/link.
func (r *Resources) RegisterPostLinkRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/sso/{connection}/link",
		r.HandlePostSSOLink,
		route.WithDecodeBody(),
		route.WithRatelimitAuthenticated(20),
		route.WithResponse(
			http.StatusOK,
			&LinkOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Where the browser goes"),
		),
		route.WithResponse(
			http.StatusForbidden,
			resterrors.NewRecentAuthRequired(),
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Linking needs a recent sign-in (RecentAuthRequired), or the identity provider is not the workspace's or cannot sign in (Forbidden)",
			),
		),
		route.WithSummary(
			loc.GetD(route.SPECS_DOC_DOMAIN, "Starts a sign-in at a workspace's identity provider for the user"),
		),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"POST /auth/{provider}/link at one of the workspace's identity providers (single sign-on, OpenID Connect or SAML): link, whose identity is linked only to an account whose email is on a domain the workspace verified, or reauth",
			),
		),
	)
	r.registerProviderLinkRoute(s)
}

// link returns a one-time start URL for the signed-in user.
func (r *Resources) link(
	ctx context.Context,
	in workspace.AuthenticatedWorkspaceUser,
	provider, intent, ret string,
) (route.Response, error) {
	if intent == signinPkg.IntentLink && !auth.RecentlyAuthenticated(&in.Session, time.Now()) {
		return route.Response{}, resterrors.NewRecentAuthRequired()
	}
	start, err := r.signin.Ticket(ctx, in.User.ID(), in.WorkspaceID, provider, intent, ret)
	if errors.Is(err, signinPkg.ErrNotAllowed) {
		return route.Response{}, resterrors.NewForbidden(
			locale.Get(ctx).Get("this workspace does not offer this provider"),
		)
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to start the sign-in: %w", err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: LinkOutput{StartURL: start}}, nil
}

// registerProviderLinkRoute registers POST /auth/{provider}/link.
func (r *Resources) registerProviderLinkRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/{provider}/link",
		r.HandlePostLink,
		route.WithDecodeBody(),
		route.WithRatelimitAuthenticated(20),
		route.WithResponse(
			http.StatusOK,
			&LinkOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Where the browser goes"),
		),
		route.WithResponse(
			http.StatusForbidden,
			resterrors.NewRecentAuthRequired(),
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Linking needs a recent sign-in (RecentAuthRequired), or the workspace does not offer the provider (Forbidden)",
			),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Starts a sign-in at a provider for the user")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Returns a one-time start URL, valid two minutes, for the signed-in user: link (link an identity at the provider to the account; needs a recent sign-in) or reauth (confirm it is the user; trade the code of the callback at POST /sessions/reauth). The browser navigates there and comes back to the web app's /auth/callback with provider, intent, return, and code or error",
			),
		),
	)
}
