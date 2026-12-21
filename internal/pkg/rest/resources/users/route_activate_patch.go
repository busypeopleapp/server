package users

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/middlewares/remoteaddr"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	usersPkg "busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleActivatePatch lets an invited person choose their password with
// the token of their invitation: it sets the password and activates the
// account, mails a confirmation, and signs them in: it answers with a
// session, as signing in would, for the workspace of the request's
// header.
func (r *Resources) HandleActivatePatch(ctx context.Context, in ActivatePatchInput) (route.Response, error) {
	loc := locale.Get(ctx)

	ownTx, tx, err := db.EnsureTx(ctx, r.db, nil)
	if err != nil {
		return route.Response{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, r.logger)

	usr, err := r.auth.ParseOneTimeToken(ctx, in.Token, mails.ActivateOTTUsage, true, tx...)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrInvalidOneTimeToken):
			return route.Response{}, resterrors.NewBadAuthentication(loc.Get("invalid or malformed one time token"))
		case errors.Is(err, auth.ErrExpiredOneTimeToken),
			errors.Is(err, auth.ErrUsedOneTimeToken),
			errors.Is(err, auth.ErrUsageOneTimeToken):
			return route.Response{}, resterrors.NewExpiredOTT()
		default:
			return route.Response{}, err
		}
	}

	active := true
	if usr, err = r.users.Update(ctx, r.auth, usr.ID(), usersPkg.UpdateParams{
		Password: &in.Password,
		Active:   &active,
	}, tx...); err != nil {
		return route.Response{}, passwordError(loc, err)
	}

	var wsID types.NullIDV7
	if in.Workspace != nil {
		wsID = in.Workspace.NullID()
	}
	if r.mailing.Enabled(ctx) {
		msg, mailErr := mails.AccountActivated(ctx, usr, wsID)
		if mailErr != nil {
			return route.Response{}, fmt.Errorf("failed to generate mail: %w", mailErr)
		}
		if _, mailErr = r.mailing.NewMail(ctx, msg, tx...); mailErr != nil {
			return route.Response{}, fmt.Errorf("failed to send mail: %w", mailErr)
		}
	}

	restricted, err := r.enrollmentRestriction(ctx, wsID)
	if err != nil {
		return route.Response{}, err
	}
	sess, err := r.auth.CreateSession(ctx, auth.CreateSessionParams{
		User:       usr,
		Long:       in.Long,
		Workspace:  wsID,
		Method:     auth.MethodPassword,
		Restricted: restricted,
		Device:     auth.NewDevice(in.Client, in.Device, in.UserAgent, remoteaddr.Get(ctx).IP),
	}, tx...)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to create session: %w", err)
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return route.Response{}, err
	}
	token, err := r.auth.CreateToken(ctx, sess)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to create token: %w", err)
	}

	out := ActivatedOutput{
		Session: SessionOutput{ID: sess.ID, Token: token, Expire: sess.Expiration},
		User:    getUserOutput(usr),
	}
	if sess.Workspace.Valid {
		out.Session.Workspace = &sess.Workspace.IDV7
	}
	if sess.Restricted.Valid {
		out.Session.Restricted = &sess.Restricted.String
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// RegisterActivatePatchRoute registers PATCH /users/activate.
func (r *Resources) RegisterActivatePatchRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	opts := tokenPasswordOptions(
		loc,
		http.StatusUnauthorized,
		loc.GetD(route.SPECS_DOC_DOMAIN, "Invalid token"),
		loc.GetD(route.SPECS_DOC_DOMAIN, "Expired or already used token"),
	)
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPatch,
		"/activate",
		r.HandleActivatePatch,
		append(opts,
			route.WithResponse(
				http.StatusOK,
				&ActivatedOutput{},
				loc.GetD(route.SPECS_DOC_DOMAIN, "Password set, account activated, user signed in"),
			),
			route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Activate an invited account")),
			route.WithDescription(
				loc.GetD(
					route.SPECS_DOC_DOMAIN,
					"Use the token of an invitation link to choose the password of an invited account, which activates it. A confirmation mail is sent, and the person is signed in: the answer holds their session, as signing in would give it, for the workspace of the request's workspace header (none without it).",
				),
			),
		)...,
	)
}

// enrollmentRestriction restricts the session of a newly activated user to
// adding a second factor when the workspace requires one: they cannot
// have one yet.
func (r *Resources) enrollmentRestriction(ctx context.Context, wsID types.NullIDV7) (string, error) {
	if !wsID.Valid {
		return "", nil
	}
	required, err := r.mfa.Required(ctx, wsID.IDV7)
	if err != nil {
		return "", fmt.Errorf("failed to read the workspace's second factor requirement: %w", err)
	}
	if !required {
		return "", nil
	}
	return auth.RestrictedMFAEnrollment, nil
}
