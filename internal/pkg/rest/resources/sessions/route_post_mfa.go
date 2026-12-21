package sessions

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	authPkg "busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePostMFA finishes a sign-in with the second factor its challenge
// asked for, and opens its session. With trust_browser, the browser skips
// the second factor in the workspace for its trust days.
func (r *Resources) HandlePostMFA(ctx context.Context, in PostMFAInput) (route.Response, error) {
	code := in.Code
	if in.Factor == mfa.KindWebAuthn {
		code = string(in.Assertion)
	}
	pending, err := r.mfa.PassChallenge(ctx, in.Challenge, in.Factor, code)
	if err != nil {
		return route.Response{}, challengeError(ctx, err)
	}
	usr, err := r.users.Get(ctx, pending.User)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read the user signing in: %w", err)
	}
	passed := in.Factor != mfa.KindSkip
	var device mfa.Device
	if passed && in.TrustBrowser && pending.Workspace.Valid {
		if device, err = r.mfa.TrustBrowser(ctx, usr.ID(), pending.Workspace.IDV7, in.UserAgent); err != nil {
			return route.Response{}, fmt.Errorf("failed to trust the browser: %w", err)
		}
	}
	return r.sessionResponse(ctx, usr, authPkg.CreateSessionParams{
		User:      usr,
		Long:      pending.Long,
		Workspace: pending.Workspace,
		Method:    authPkg.Method(pending.Method),
		MFA:       passed,
		Device:    newDevice(ctx, in.Client, in.Device, in.UserAgent),
	}, device)
}

// RegisterPostMFARoute registers POST /sessions/mfa.
func (r *Resources) RegisterPostMFARoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/mfa",
		r.HandlePostMFA,
		route.WithDecodeBody(),
		route.WithRatelimitAnonymous(30),
		route.WithResponse(
			http.StatusCreated,
			&PostOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Created session information, with the device token of a trusted browser"),
		),
		route.WithResponse(
			http.StatusUnauthorized,
			resterrors.NewMfaInvalid(),
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"A wrong code (MfaInvalid, data.attempts_left), or a challenge expired (MfaChallengeExpired): sign in again then",
			),
		),
		route.WithResponse(
			http.StatusTooManyRequests,
			resterrors.NewMfaTooManyAttempts(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "Too many wrong codes: the challenge is over, sign in again"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Answers a sign-in's second factor")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Answers the mfa challenge of POST /sessions with a code of an authenticator app, a security key (assertion for the webauthn options of the challenge) or a recovery code (used up), or skips an optional one, and opens the session. trust_browser makes the browser skip the second factor in the workspace for its trust days: keep the device token returned",
			),
		),
	)
}

// challengeError is the REST error of a challenge not passed.
func challengeError(ctx context.Context, err error) error {
	if attempt, ok := errors.AsType[*mfa.InvalidAttemptError](err); ok {
		return resterrors.NewMfaInvalid().WithAttemptsLeft(attempt.AttemptsLeft)
	}
	switch {
	case errors.Is(err, mfa.ErrChallengeExpired):
		return resterrors.NewMfaChallengeExpired()
	case errors.Is(err, mfa.ErrTooManyAttempts):
		return resterrors.NewMfaTooManyAttempts()
	case errors.Is(err, mfa.ErrSkipNotAllowed):
		restErr := resterrors.NewInvalidRequest()
		restErr.FieldError("factor", locale.Get(ctx).Get("this second factor cannot be skipped"))
		return restErr
	default:
		return fmt.Errorf("failed to check the second factor: %w", err)
	}
}
