package auth

import (
	"net/http"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/users"
)

// AuthenticatedInstanceAdmin requires the user to be an authenticated instance administrator.
type AuthenticatedInstanceAdmin struct {
	AuthenticatedUser
}

// AuthenticatedUser requires an authenticated user session.
type AuthenticatedUser struct {
	MaybeAuthenticatedUser
}

// MaybeAuthenticatedUser populates user/session from context if present, but does not require authentication.
// For a request made with an integration's token, User is the integration's bot and Session holds only its id
// (`Session.User`, no session id): handlers name the caller either way.
type MaybeAuthenticatedUser struct {
	Session repository.Session
	User    users.User
}

// Check populates session and user from the request context. A request
// made with an integration's token passes only when the route opens to it
// (see [CheckIntegration]). A session restricted to adding a second factor
// passes only the routes registered with
// route.WithAllowedInRestrictedSession (MfaEnrollmentRequired).
func (u *MaybeAuthenticatedUser) Check(r *http.Request) error {
	if err := CheckIntegration(r); err != nil {
		return err
	}
	sess := authctx.GetSession(r.Context())
	if sess != nil {
		u.Session = *sess
		if sess.Restricted.Valid && !route.AllowsRestrictedSession(r) {
			return resterrors.NewMfaEnrollmentRequired()
		}
	}

	u.User = authctx.GetUser(r.Context())
	if u.User != nil && sess == nil && IsIntegration(r.Context()) {
		u.Session = repository.Session{User: u.User.ID()}
	}

	return nil
}

// Check validates that the request has an authenticated user session, or
// an integration's token the route opens to: its bot is the user then,
// without a session.
func (u *AuthenticatedUser) Check(r *http.Request) error {
	if err := u.MaybeAuthenticatedUser.Check(r); err != nil {
		return err
	}

	loc := locale.Get(r.Context())
	msg := loc.Get("You must be an authenticated user to access this resource")

	if u.User == nil {
		return resterrors.NewForbidden(msg)
	}

	if u.Session.ID.Zero() && !IsIntegration(r.Context()) {
		return resterrors.NewForbidden(msg)
	}

	return nil
}

// Check validates that the request has an authenticated instance
// administrator. An integration's token never passes. When the instance
// requires a second factor of its admins, a session without one is
// refused (MfaRequired, or MfaEnrollmentRequired for an admin who has
// none).
func (u *AuthenticatedInstanceAdmin) Check(r *http.Request) error {
	if err := RefuseIntegration(r.Context()); err != nil {
		return err
	}
	if err := u.AuthenticatedUser.Check(r); err != nil {
		return err
	}
	msg := locale.Get(r.Context()).Get("You must be an authenticated instance administrator to access this resource")

	if !u.User.InstanceAdmin() {
		return resterrors.NewForbidden(msg)
	}

	return refuseAdminWithoutMFA(r)
}
