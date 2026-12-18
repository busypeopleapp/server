package users

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleRecoverPatch handles the PATCH request for user credentials recovering.
func (r *Resources) HandleRecoverPatch(ctx context.Context, in RecoverPatchInput) (http.Header, error) {
	loc := locale.Get(ctx)
	tx, err := r.db.Write().GetConn().Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	committed := false

	defer func(hasCommitted *bool) {
		if *hasCommitted {
			return
		}
		if rollbackErr := tx.Rollback(ctx); rollbackErr != nil {
			r.logger.Warn("failed to rollback", zap.Error(rollbackErr))
		}
	}(&committed)

	usr, err := r.auth.ParseOneTimeToken(ctx, in.Token, mails.RecoverOTTUsage, true, tx)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrExpiredOneTimeToken):
			return nil, resterrors.NewExpiredOTT()
		case errors.Is(err, auth.ErrInvalidOneTimeToken):
			return nil, resterrors.NewBadAuthentication(loc.Get("invalid or malformed one time token"))
		default:
			return nil, err
		}
	}

	// In the token's transaction: the password changes only with the
	// token used, and the trusted browsers forgotten.
	if errPass := usr.SetPassword(ctx, r.auth, in.Password, tx); errPass != nil {
		return nil, passwordError(loc, errPass)
	}
	// Whoever reset the password must pass the second factor again on
	// the browsers that skipped it.
	if err = r.mfa.ForgetBrowsers(ctx, usr.ID(), tx); err != nil {
		return nil, fmt.Errorf("failed to forget the trusted browsers: %w", err)
	}
	// A recovery has no session of its own: ticked, every session ends.
	var ended []types.IDV7
	if in.SignOutOtherSessions {
		if ended, err = r.auth.EndOtherSessions(
			ctx, usr.ID(), types.NullIDV7{}, auth.EndReasonPasswordReset, tx,
		); err != nil {
			return nil, err
		}
	}

	if err = r.recoveredMail(ctx, usr, in, tx); err != nil {
		return nil, err
	}

	if commitErr := tx.Commit(ctx); commitErr != nil {
		return nil, fmt.Errorf("failed to commit: %w", commitErr)
	}

	committed = true
	// A sign-in between the write and the commit may have cached the
	// account with its old password, and a request the sessions as active.
	usr.ForgetCache(ctx)
	if len(ended) > 0 {
		r.auth.ForgetSessions(ctx, ended)
	}
	users.AccountsRecoveriesTotal.Inc("completed")
	return nil, nil
}

// RegisterRecoverPatchRoute registers the PATCH request for user credentials recovering.
func (r *Resources) RegisterRecoverPatchRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	opts := tokenPasswordOptions(
		loc,
		http.StatusForbidden,
		loc.GetD(route.SPECS_DOC_DOMAIN, "Invalid token"),
		loc.GetD(route.SPECS_DOC_DOMAIN, "Expired token"),
	)
	rest.AddNoOutputRoute(
		s,
		ResourceID,
		http.MethodPatch,
		"/recover",
		r.HandleRecoverPatch,
		append(opts,
			route.WithResponse(
				http.StatusNoContent,
				&UserOutput{},
				loc.GetD(route.SPECS_DOC_DOMAIN, "Password is updated"),
			),
			route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Update password with a OTT")),
			route.WithDescription(
				loc.GetD(
					route.SPECS_DOC_DOMAIN,
					"Use a one time token received by email to update user password. With sign_out_other_sessions, every session of the user ends (reason password_reset); the web ticks it by default. The trusted browsers are forgotten either way, and the confirmation mail says whether the sessions were signed out.",
				),
			),
		)...,
	)
}

// recoveredMail sends the account recovered mail, in the recovery's
// transaction, when mailing is on.
func (r *Resources) recoveredMail(ctx context.Context, usr users.User, in RecoverPatchInput, tx pgx.Tx) error {
	if !r.mailing.Enabled(ctx) {
		return nil
	}
	var wsID types.NullIDV7
	if in.Workspace != nil {
		wsID = in.Workspace.NullID()
	}
	msg, err := mails.AccountRecovered(ctx, usr, wsID, in.SignOutOtherSessions)
	if err != nil {
		return fmt.Errorf("failed to generate mail: %w", err)
	}
	if _, err = r.mailing.NewMail(ctx, msg, tx); err != nil {
		return fmt.Errorf("failed to send mail: %w", err)
	}
	return nil
}

// tokenPasswordOptions are the route options shared by the routes that
// set a password with a one-time token: the body, the refusals
// (invalidStatus with invalid for a bad token, 410 with expired for an
// expired or used one, 422 for a refused password) and the rate limits.
func tokenPasswordOptions(loc i18n.Locale, invalidStatus int, invalid, expired string) []route.Option {
	return []route.Option{
		route.WithDecodeBody(),
		route.WithResponse(invalidStatus, &resterrors.Error{}, invalid),
		route.WithResponse(http.StatusGone, &resterrors.Error{}, expired),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Invalid password (field error on password)"),
		),
		route.WithRatelimitAnonymous(5),
		route.WithRatelimitAuthenticated(5),
	}
}

// passwordError maps the errors of setting a password to REST errors: a
// refused password is a field error on `password`, like any validation
// error.
func passwordError(loc i18n.Locale, err error) error {
	var reason string
	switch {
	case errors.Is(err, auth.ErrPasswordEmpty):
		reason = loc.GetC("password error", "empty")
	case errors.Is(err, auth.ErrPasswordTooCommon):
		reason = loc.GetC("password error", "too common")
	case errors.Is(err, auth.ErrPasswordTooShort):
		reason = loc.GetC("password error", "too short")
	case errors.Is(err, auth.ErrPasswordTooSimple):
		reason = loc.GetC("password error", "too simple")
	default:
		return err
	}
	e := resterrors.NewInvalidRequest()
	e.FieldError("password", reason)
	return e
}
