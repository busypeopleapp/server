package sessions

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/signin"
)

//go:generate bptool inputs -in $GOFILE

// HandlePostReauth confirms it is the user of the session, with their
// password, a security key or a code of their authenticator app: the session then counts
// as a recent sign-in, which changes to the second factors need.
func (r *Resources) HandlePostReauth(ctx context.Context, in PostReauthInput) (route.Response, error) {
	if err := r.checkIdentity(ctx, in); err != nil {
		return route.Response{}, err
	}
	sess, err := r.auth.Reauthenticated(ctx, in.Session.ID)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to record the confirmation: %w", err)
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response: GetOutput{
			Session: getSessionOutput(*sess, "", r.methodName(ctx, sess.Method)),
			User:    getUserOutput(in.User),
		},
	}, nil
}

// RegisterPostReauthRoute registers POST /sessions/reauth.
func (r *Resources) RegisterPostReauthRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/reauth",
		r.HandlePostReauth,
		route.WithDecodeBody(),
		route.WithAllowedInRestrictedSession(),
		route.WithRatelimitAuthenticated(20),
		route.WithResponse(
			http.StatusOK,
			&GetOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The session, now a recent sign-in (its token is not repeated)"),
		),
		route.WithResponse(
			http.StatusUnauthorized,
			resterrors.NewBadAuthentication(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "Wrong password (BadAuthentication), code or security key (MfaInvalid)"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Confirms it is the user")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Confirms it is the user of the session with their password (their directory password for a session opened with an LDAP identity provider), a code of their authenticator app, a security key (ceremony and assertion, from POST /sessions/reauth/options), or a sign-in at a provider linked to the account (signin_code, from the callback of POST /auth/{provider}/link with intent reauth). The session then counts as a recent sign-in for five minutes: changes to the second factors need one (RecentAuthRequired otherwise)",
			),
		),
	)
}

// HandlePostReauthOptions asks the browser for one of the user's security
// keys, to confirm it is them at POST /sessions/reauth.
func (r *Resources) HandlePostReauthOptions(ctx context.Context, in PostReauthOptionsInput) (route.Response, error) {
	a, err := r.mfa.StartAssertion(ctx, in.User.ID(), in.Session.Workspace)
	if errors.Is(err, mfa.ErrNoFactor) || errors.Is(err, mfa.ErrKindDisabled) {
		return route.Response{}, resterrors.NewMfaNotSetUp()
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to start the assertion: %w", err)
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response:   AssertionOutput{Ceremony: a.Ceremony, Options: a.Options, Expires: a.Expires},
	}, nil
}

// RegisterPostReauthOptionsRoute registers POST /sessions/reauth/options.
func (r *Resources) RegisterPostReauthOptionsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/reauth/options",
		r.HandlePostReauthOptions,
		route.WithAllowedInRestrictedSession(),
		route.WithRatelimitAuthenticated(20),
		route.WithResponse(
			http.StatusOK,
			&AssertionOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The options to pass to navigator.credentials.get"),
		),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			resterrors.NewMfaNotSetUp(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "The user has no security key"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Asks for a security key")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Starts a confirmation with one of the user's security keys: pass options to navigator.credentials.get, then send its result to POST /sessions/reauth with the ceremony",
			),
		),
	)
}

// checkIdentity checks the password of the session's user, a sign-in at a
// provider they linked (its one-time code), an assertion of one of their
// security keys, or else a code of their authenticator app.
func (r *Resources) checkIdentity(ctx context.Context, in PostReauthInput) error {
	if in.SignInCode != "" {
		_, err := r.signin.TradeReauth(ctx, in.SignInCode, in.User.ID())
		if errors.Is(err, signin.ErrInvalidCode) {
			return resterrors.NewBadAuthentication()
		}
		if err != nil {
			return fmt.Errorf("failed to trade the sign-in code: %w", err)
		}
		return nil
	}
	if len(in.Assertion) > 0 {
		err := r.mfa.VerifyAssertion(ctx, in.User.ID(), in.Ceremony, in.Assertion)
		if errors.Is(err, mfa.ErrInvalidCode) || errors.Is(err, mfa.ErrKindDisabled) ||
			errors.Is(err, mfa.ErrNoSuchEnrollment) || errors.Is(err, mfa.ErrNoFactor) {
			return resterrors.NewMfaInvalid()
		}
		if err != nil {
			return fmt.Errorf("failed to check the security key: %w", err)
		}
		return nil
	}
	if in.Password != "" {
		return r.checkPassword(ctx, in)
	}
	err := r.mfa.Verify(ctx, in.User.ID(), mfa.KindTOTP, in.Code)
	if errors.Is(err, mfa.ErrInvalidCode) || errors.Is(err, mfa.ErrKindDisabled) {
		return resterrors.NewMfaInvalid()
	}
	if err != nil {
		return fmt.Errorf("failed to check the code: %w", err)
	}
	return nil
}

// checkPassword checks the user's password: the directory's for a session
// opened with an LDAP connection, the account's otherwise.
func (r *Resources) checkPassword(ctx context.Context, in PostReauthInput) error {
	ok, err := r.signin.ReauthLDAP(ctx, in.User.ID(), in.Session.Workspace, in.Session.Method, in.Password)
	switch {
	case errors.Is(err, signin.ErrNotAllowed):
	case errors.Is(err, signin.ErrTooManyAttempts):
		return resterrors.NewRateLimit()
	case errors.Is(err, signin.ErrDirectoryUnavailable):
		return resterrors.NewDirectoryUnavailable()
	case err != nil:
		return fmt.Errorf("failed to check the directory password: %w", err)
	case !ok:
		return resterrors.NewBadAuthentication()
	default:
		return nil
	}
	usr, err := r.auth.Classic(ctx, in.User.Email(), in.Password)
	if err != nil {
		return fmt.Errorf("failed to check credentials: %w", err)
	}
	if usr == nil || usr.ID() != in.User.ID() {
		return resterrors.NewBadAuthentication()
	}
	return nil
}
