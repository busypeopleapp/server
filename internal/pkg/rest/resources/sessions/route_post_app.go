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

// HandlePostApp hands the browser's sign-in to a desktop, mobile or
// command line app: a one-time code bound to the app's PKCE challenge,
// which only the app can trade, at POST /sessions with its verifier. The
// app's session is in the browser session's workspace; outside any, on the
// admin host, for instance admins only (NotInstanceAdmin otherwise). It
// counts as a recent sign-in no longer than the browser's session does.
// With intent reauth, the code instead confirms it is the user in the app,
// at POST /sessions/reauth: the browser's session must have confirmed it
// recently (RecentAuthRequired otherwise). Out of band (signin.AppOOB),
// the code is short and the browser shows it.
func (r *Resources) HandlePostApp(ctx context.Context, in PostAppInput) (route.Response, error) {
	if !in.Session.Workspace.Valid && !in.User.InstanceAdmin() {
		return route.Response{}, resterrors.NewNotInstanceAdmin()
	}
	intent := signin.IntentApp
	if in.Intent == appIntentReauth {
		if !authPkg.RecentlyAuthenticated(&in.Session, time.Now()) {
			return route.Response{}, resterrors.NewRecentAuthRequired()
		}
		intent = signin.IntentAppReauth
	}
	code, err := r.signin.AppCode(ctx, signin.AppParams{
		Intent:          intent,
		User:            in.User.ID(),
		Workspace:       in.Session.Workspace,
		Method:          in.Session.Method,
		MFA:             in.Session.Mfa,
		AuthenticatedAt: in.Session.AuthenticatedAt,
		Challenge:       in.Challenge,
		Redirect:        in.Redirect,
	})
	if errors.Is(err, signin.ErrBadRedirect) {
		return route.Response{}, resterrors.NewInvalidRequest()
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to make the app code: %w", err)
	}
	out := AppOutput{Code: code.Code, Expires: code.Expires}
	if in.Redirect != signin.AppOOB {
		out.Redirect = in.Redirect + "?" + url.Values{"code": {code.Code}, "state": {in.State}}.Encode()
	}
	return route.Response{StatusCode: http.StatusCreated, Response: out}, nil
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
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The one-time code, and where the browser goes to hand it to the app (none out of band: the browser shows the code)",
			),
		),
		route.WithResponse(
			http.StatusForbidden,
			resterrors.NewNotInstanceAdmin(),
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"A session outside any workspace (the admin host) of a user who is not an instance admin (NotInstanceAdmin), or, with intent reauth, a session that did not confirm it was the user in the last five minutes (RecentAuthRequired: POST /sessions/reauth in the browser first)",
			),
		),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			resterrors.NewInvalidRequest(),
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"A redirect_uri that is not the app's, or a challenge that is not S256 (InvalidRequest)",
			),
		),
		route.WithSummary(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Hands the sign-in, or a confirmation that it is the user, to a desktop, mobile or command line app",
			),
		),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Gives a one-time code that a desktop, mobile or command line app trades at POST /sessions with code and code_verifier for its own long session, with the same sign-in method and second factor. The code is bound to the app's PKCE challenge (S256): only the app that made it can trade it. The session is in the workspace of the caller's session (trade it with that workspace's X-Busypeople-Workspace header). A caller's session outside any workspace, on the admin host, gives a session outside any workspace too (trade it without the header): to instance admins only. redirect_uri is the app's scheme (busypeople://auth/callback) or its loopback server (http://127.0.0.1:<port>/callback, or [::1]), and the code lives two minutes: the browser goes to redirect, which carries the code and the app's state. Out of band, for an app that cannot take the code itself (a command line app over SSH), redirect_uri is urn:ietf:wg:oauth:2.0:oob: the code is 12 characters of Crockford's base32 (0-9 and A-Z without I, L, O, U), which the browser shows and the user types in the app (its case, spaces and dashes do not matter), it lives ten minutes, and there is no redirect. The app's session keeps the time the caller's session last confirmed it was the user: it counts as a recent sign-in no longer than the caller's does. With intent reauth, the code confirms it is the user in the app instead, for a user who can only confirm with a method the browser has (a security key, a passkey, a provider): the caller's session must have confirmed it in the last five minutes (RecentAuthRequired otherwise: confirm in the browser, then ask again), and the app trades the code at POST /sessions/reauth with code and code_verifier, with its own session, in the same workspace; its session then counts as a recent sign-in from when the browser confirmed. A code of one intent is refused by the other's route. The web app calls it when the user chooses to open the app, or to confirm in the app, never on its own",
			),
		),
	)
}

// postAppCode opens the app's session from a code of POST
// /sessions/app and the app's PKCE verifier: always a long one, with
// the browser's sign-in method, second factor and time it last confirmed
// it was the user, and no second factor asked again.
func (r *Resources) postAppCode(ctx context.Context, in PostInput, wsID types.NullIDV7) (route.Response, error) {
	signed, err := r.signin.TradeApp(ctx, in.Code, in.CodeVerifier, wsID)
	if errors.Is(err, signin.ErrInvalidCode) {
		return route.Response{}, resterrors.NewBadAuthentication()
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to trade the app code: %w", err)
	}
	return r.sessionResponse(ctx, signed.User, authPkg.CreateSessionParams{
		User:            signed.User,
		Long:            true,
		Workspace:       wsID,
		Method:          authPkg.Method(signed.Provider),
		MFA:             signed.MFA,
		Device:          newDevice(ctx, in.Client, in.Device, in.UserAgent),
		AuthenticatedAt: signed.AuthenticatedAt,
	}, mfa.Device{})
}

// appIntentReauth is the intent of POST /sessions/app that confirms it is
// the user in the app, instead of opening its session.
const appIntentReauth = "reauth"
