package sessions

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	authPkg "busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/connections"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/remoteaddr"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/signin"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandlePost signs a user in with their email and password: at the
// workspace's LDAP directory when one signs the email in, else with the
// account's password. In a
// workspace, an email outside its allowed email domains, or a password the
// workspace turned off for its identity providers, is refused, but only
// once the credentials are valid, so that the answer never tells which
// emails have an account. A user with a second factor then gets a
// challenge to answer at POST /sessions/mfa, unless the browser's device
// token is still trusted in the workspace.
func (r *Resources) HandlePost(ctx context.Context, in PostInput) (route.Response, error) {
	if in.Code != "" {
		return r.postCode(ctx, in)
	}
	if in.Workspace != nil {
		resp, handled, err := r.postLDAP(ctx, in)
		if handled {
			return resp, err
		}
	} else if in.Connection.Valid {
		return route.Response{}, resterrors.NewBadAuthentication()
	}
	usr, err := r.auth.Classic(ctx, in.Email, in.Password)
	if err != nil && !errors.Is(err, authPkg.ErrNotValidatedYet) {
		return route.Response{}, fmt.Errorf("failed to check credentials: %w", err)
	}
	// An account not activated yet has no password to check: like a wrong
	// one, so that the answer never tells which emails were invited.
	if usr == nil {
		return route.Response{}, resterrors.NewBadAuthentication()
	}

	var wsID types.NullIDV7
	if in.Workspace != nil {
		wsID = in.Workspace.NullID()
		allowed, errAllowed := r.wsSettings.EmailAllowed(ctx, wsID.IDV7, usr.Email())
		if errAllowed != nil {
			return route.Response{}, fmt.Errorf("failed to check the email domain: %w", errAllowed)
		}
		if !allowed {
			return route.Response{}, resterrors.NewEmailDomainNotAllowed()
		}
		allowed, errAllowed = r.signin.PasswordAllowed(ctx, wsID.IDV7)
		if errAllowed != nil {
			return route.Response{}, fmt.Errorf("failed to check the password sign-in: %w", errAllowed)
		}
		if !allowed {
			return route.Response{}, resterrors.NewSignInMethodRevoked().WithMethod(string(authPkg.MethodPassword))
		}
	}

	pending := mfa.Pending{User: usr.ID(), Workspace: wsID, Long: in.Long, Method: string(authPkg.MethodPassword)}
	return r.secondFactor(ctx, usr, pending, in.DeviceToken, newDevice(ctx, in.Client, in.Device, in.UserAgent))
}

// RegisterPostRoute registers the session POST route on the server.
func (r *Resources) RegisterPostRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"",
		r.HandlePost,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusCreated,
			&PostOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Created session information"),
		),
		route.WithResponse(
			http.StatusOK,
			&PostOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "A second factor is needed: answer mfa at POST /sessions/mfa"),
		),
		route.WithResponse(
			http.StatusUnauthorized,
			resterrors.NewEmailDomainNotAllowed(),
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Wrong email or password (the directory's for an LDAP identity provider), or an unknown, expired or used code (BadAuthentication), or, with valid ones, an email outside the workspace's allowed email domains (EmailDomainNotAllowed), or a workspace that signs its members in with its identity providers only (SignInMethodRevoked, method password), or an LDAP identity provider that cannot sign in (SignInMethodRevoked, its method)",
			),
		),
		route.WithResponse(
			http.StatusTooManyRequests,
			resterrors.NewRateLimit(),
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Too many LDAP sign-ins of this email, or from this address, lately (RateLimit)",
			),
		),
		route.WithResponse(
			http.StatusServiceUnavailable,
			resterrors.NewDirectoryUnavailable(),
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The workspace's LDAP directory could not be reached (DirectoryUnavailable)",
			),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Creates a session")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Creates a new session and returns the JWT token to use it, from email and password (checked at the workspace's LDAP directory when one of its LDAP identity providers signs the email in, or at the one named by connection; with the account's password otherwise), or from code, the one-time code a sign-in at a provider handed the web app's /auth/callback (its identity is linked on its first sign-in, and an invited account is activated with intent activate), or the one of POST /sessions/app with its code_verifier, for a desktop, mobile or command line app (a long session, which keeps the browser's sign-in method and second factor). In a workspace (X-Busypeople-Workspace header), the session works only there, and an email outside the workspace's allowed email domains is refused once the credentials are checked. A user with a second factor gets mfa instead (200), to answer at POST /sessions/mfa, unless device_token is a browser still trusted in the workspace. In a workspace that requires a second factor, a user who has none gets a session restricted to adding one",
			),
		),
	)
}

// postLDAP signs a user in at the workspace's LDAP directory: handled is
// false when no LDAP connection signs the email in, which then signs in
// with its password. Like a password, a wrong one, or an account that
// cannot sign in, is BadAuthentication; the second factor is required as
// after a password.
func (r *Resources) postLDAP(ctx context.Context, in PostInput) (route.Response, bool, error) {
	var address string
	if ip := remoteaddr.Get(ctx).IP; ip != nil {
		address = ip.String()
	}
	wsID := in.Workspace.NullID()
	signed, err := r.signin.LDAPSignIn(ctx, signin.LDAPParams{
		Workspace: wsID.IDV7, Email: in.Email, Password: in.Password, Connection: in.Connection, Address: address,
	})
	if errors.Is(err, signin.ErrNoLDAP) {
		return route.Response{}, false, nil
	}
	if err != nil {
		return route.Response{}, true, ldapError(in, err)
	}
	pending := mfa.Pending{User: signed.User.ID(), Workspace: wsID, Long: in.Long, Method: signed.Provider}
	resp, err := r.secondFactor(
		ctx,
		signed.User,
		pending,
		in.DeviceToken,
		newDevice(ctx, in.Client, in.Device, in.UserAgent),
	)
	return resp, true, err
}

// ldapError is the REST error of an LDAP sign-in.
func ldapError(in PostInput, err error) error {
	if flowErr, ok := errors.AsType[*signin.FlowError](err); ok {
		switch flowErr.Code {
		case signin.ErrorEmailDomainNotAllowed:
			return resterrors.NewEmailDomainNotAllowed()
		case signin.ErrorAccountNotActivated:
			return resterrors.NewAccountNotActivated()
		}
		return resterrors.NewBadAuthentication()
	}
	switch {
	case errors.Is(err, signin.ErrBadCredentials):
		return resterrors.NewBadAuthentication()
	case errors.Is(err, signin.ErrNotAllowed):
		return resterrors.NewSignInMethodRevoked().WithMethod(connections.KindLDAP + ":" + in.Connection.IDV7.String())
	case errors.Is(err, signin.ErrTooManyAttempts):
		return resterrors.NewRateLimit()
	case errors.Is(err, signin.ErrDirectoryUnavailable):
		return resterrors.NewDirectoryUnavailable()
	}
	return fmt.Errorf("failed to sign in at the directory: %w", err)
}

// postCode opens the session of a sign-in at a provider, from the
// one-time code it handed the web app. The second factor is only proposed
// (optional challenge), unless the workspace requires one; a provider that
// already checked one (Apple, Microsoft with mfa in amr) skips it.
func (r *Resources) postCode(ctx context.Context, in PostInput) (route.Response, error) {
	var wsID types.NullIDV7
	if in.Workspace != nil {
		wsID = in.Workspace.NullID()
	}
	if in.CodeVerifier != "" {
		return r.postAppCode(ctx, in, wsID)
	}
	signed, err := r.signin.TradeSignIn(ctx, in.Code, wsID)
	if errors.Is(err, signin.ErrInvalidCode) {
		return route.Response{}, resterrors.NewBadAuthentication()
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to trade the sign-in code: %w", err)
	}
	if signed.MFA {
		return r.sessionResponse(ctx, signed.User, authPkg.CreateSessionParams{
			User:      signed.User,
			Long:      in.Long,
			Workspace: wsID,
			Method:    authPkg.Method(signed.Provider),
			MFA:       true,
			Device:    newDevice(ctx, in.Client, in.Device, in.UserAgent),
		}, mfa.Device{})
	}
	pending := mfa.Pending{
		User:      signed.User.ID(),
		Workspace: wsID,
		Long:      in.Long,
		Method:    signed.Provider,
		Optional:  true,
	}
	return r.secondFactor(ctx, signed.User, pending, in.DeviceToken, newDevice(ctx, in.Client, in.Device, in.UserAgent))
}

// secondFactor asks a sign-in with valid credentials for the second factor
// it needs, or opens its session.
func (r *Resources) secondFactor(
	ctx context.Context,
	usr users.User,
	pending mfa.Pending,
	deviceToken string,
	device authPkg.Device,
) (route.Response, error) {
	outcome, err := r.mfa.SignIn(ctx, pending, deviceToken)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to check the second factor: %w", err)
	}
	if outcome.Challenge != nil {
		return r.challengeResponse(ctx, pending.Workspace, *outcome.Challenge)
	}

	params := authPkg.CreateSessionParams{
		User:      usr,
		Long:      pending.Long,
		Workspace: pending.Workspace,
		Method:    authPkg.Method(pending.Method),
		MFA:       outcome.MFA,
		Device:    device,
	}
	if outcome.EnrollmentRequired {
		params.Restricted = authPkg.RestrictedMFAEnrollment
	}
	return r.sessionResponse(ctx, usr, params, outcome.Device)
}

// challengeResponse answers a sign-in with the second factor it needs.
func (r *Resources) challengeResponse(
	ctx context.Context,
	workspace types.NullIDV7,
	challenge mfa.Challenge,
) (route.Response, error) {
	var trustDays int64
	if workspace.Valid {
		var err error
		if trustDays, err = r.mfa.TrustDays(ctx, workspace.IDV7); err != nil {
			return route.Response{}, fmt.Errorf("failed to read the trust days: %w", err)
		}
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response: PostOutput{MFA: &MFAOutput{
			Challenge:    challenge.Token,
			Expires:      challenge.Expires,
			AttemptsLeft: challenge.AttemptsLeft,
			Factors:      challenge.Factors,
			Optional:     challenge.Optional,
			TrustDays:    trustDays,
			WebAuthn:     challenge.WebAuthn,
		}},
	}, nil
}

// sessionResponse opens a session and answers with it, and with the
// browser's device token when it is trusted.
func (r *Resources) sessionResponse(
	ctx context.Context,
	usr users.User,
	params authPkg.CreateSessionParams,
	device mfa.Device,
) (route.Response, error) {
	sess, err := r.auth.CreateSession(ctx, params)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to create session: %w", err)
	}
	token, err := r.auth.CreateToken(ctx, sess)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to create token: %w", err)
	}
	out := PostOutput{
		User:    new(getUserOutput(usr)),
		Session: new(getSessionOutput(*sess, token, r.methodName(ctx, sess.Method))),
	}
	if device.Token != "" {
		out.Device = &DeviceOutput{Token: device.Token, Expires: device.Expires}
	}
	return route.Response{StatusCode: http.StatusCreated, Response: out}, nil
}

// newDevice is the device of a sign-in request.
func newDevice(ctx context.Context, client, device, userAgent string) authPkg.Device {
	return authPkg.NewDevice(client, device, userAgent, remoteaddr.Get(ctx).IP)
}
