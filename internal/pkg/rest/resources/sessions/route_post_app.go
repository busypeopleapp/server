package sessions

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	authPkg "busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/signin"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandlePostApp hands the browser's sign-in to a desktop or mobile app: a
// one-time code bound to the app's PKCE challenge, which only the app can
// trade, at POST /sessions with its verifier. The browser's session must
// be a workspace's: the app opens one session per workspace.
func (r *Resources) HandlePostApp(ctx context.Context, in PostAppInput) (route.Response, error) {
	if !in.Session.Workspace.Valid {
		return route.Response{}, resterrors.NewInvalidRequest()
	}
	code, err := r.signin.AppCode(ctx, signin.AppParams{
		User:      in.User.ID(),
		Workspace: in.Session.Workspace.IDV7,
		Method:    in.Session.Method,
		MFA:       in.Session.Mfa,
		Challenge: in.Challenge,
		Redirect:  in.Redirect,
	})
	if errors.Is(err, signin.ErrBadRedirect) {
		return route.Response{}, resterrors.NewInvalidRequest()
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to make the app code: %w", err)
	}
	return route.Response{
		StatusCode: http.StatusCreated,
		Response: AppOutput{
			Code:     code,
			Redirect: in.Redirect + "?" + url.Values{"code": {code}, "state": {in.State}}.Encode(),
			Expires:  time.Now().Add(signin.CodeTTL),
		},
	}, nil
}

// RegisterPostAppRoute registers POST /sessions/app.
func (r *Resources) RegisterPostAppRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/app",
		r.HandlePostApp,
		route.WithDecodeBody(),
		route.WithRatelimitAuthenticated(20),
		route.WithResponse(
			http.StatusCreated,
			&AppOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The one-time code, and where the browser goes to hand it to the app"),
		),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			resterrors.NewInvalidRequest(),
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"A redirect_uri that is not the app's, a challenge that is not S256, or a session outside a workspace (InvalidRequest)",
			),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Hands the sign-in to a desktop or mobile app")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Gives a one-time code, valid two minutes, that a desktop or mobile app trades at POST /sessions with code and code_verifier for its own long session in the workspace of the caller's session, with the same sign-in method and second factor. The code is bound to the app's PKCE challenge (S256): only the app that made it can trade it. redirect_uri is the app's scheme (busypeople://auth/callback) or its loopback server (http://127.0.0.1:<port>/callback, or [::1]); the browser goes to redirect, which carries the code and the app's state. The web app calls it when the user chooses to open the app, never on its own",
			),
		),
	)
}

// postAppCode opens the app's session from a code of POST
// /sessions/app and the app's PKCE verifier: always a long one, with
// the browser's sign-in method and second factor, and no second factor
// asked again.
func (r *Resources) postAppCode(ctx context.Context, in PostInput, wsID types.NullIDV7) (route.Response, error) {
	signed, err := r.signin.TradeApp(ctx, in.Code, in.CodeVerifier, wsID)
	if errors.Is(err, signin.ErrInvalidCode) {
		return route.Response{}, resterrors.NewBadAuthentication()
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to trade the app code: %w", err)
	}
	return r.sessionResponse(ctx, signed.User, authPkg.CreateSessionParams{
		User:      signed.User,
		Long:      true,
		Workspace: wsID,
		Method:    authPkg.Method(signed.Provider),
		MFA:       signed.MFA,
		Device:    newDevice(ctx, in.Client, in.UserAgent),
	}, mfa.Device{})
}
