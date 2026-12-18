package users

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	usersPkg "busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandlePatchMePassword changes the caller's own password, proven by the
// current one, or sets a first one on an account that signs in only with
// an identity provider or a directory, proven by a recent sign-in (the
// user is told by mail). The trusted browsers are forgotten, like at
// recovery; with sign_out_other_sessions, the other sessions end
// (password_changed), in the same transaction.
func (r *Resources) HandlePatchMePassword(ctx context.Context, in PatchMePasswordInput) (http.Header, error) {
	loc := locale.Get(ctx)
	usr := in.User
	first := !usr.HasPassword()
	if err := r.checkPasswordProof(loc, in, first); err != nil {
		return nil, err
	}

	tx, err := r.db.Write().GetConn().Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	committed := false
	defer func() {
		if committed {
			return
		}
		if rollbackErr := tx.Rollback(ctx); rollbackErr != nil {
			r.logger.Warn("failed to rollback", zap.Error(rollbackErr))
		}
	}()

	if err = usr.SetPassword(ctx, r.auth, in.Password, tx); err != nil {
		return nil, passwordError(loc, err)
	}
	if err = r.mfa.ForgetBrowsers(ctx, usr.ID(), tx); err != nil {
		return nil, fmt.Errorf("failed to forget the trusted browsers: %w", err)
	}
	if first {
		if err = r.passwordAddedMail(ctx, usr, in.Session.Workspace, tx); err != nil {
			return nil, err
		}
	}
	var ended []types.IDV7
	if in.SignOutOtherSessions {
		if ended, err = r.auth.EndOtherSessions(
			ctx, usr.ID(), types.NewNullIDV7FromIDV7(&in.Session.ID), auth.EndReasonPasswordChanged, tx,
		); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("failed to commit: %w", err)
	}
	committed = true
	usr.ForgetCache(ctx)
	if len(ended) > 0 {
		r.auth.ForgetSessions(ctx, ended)
	}
	return nil, nil
}

// RegisterPatchMePasswordRoute registers PATCH /users/me/password.
func (r *Resources) RegisterPatchMePasswordRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPatch, "/me/password", r.HandlePatchMePassword,
		route.WithDecodeBody(),
		route.WithRatelimitAuthenticated(5),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Password changed")),
		route.WithResponse(
			http.StatusForbidden,
			resterrors.NewRecentAuthRequired(),
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"A first password needs a recent sign-in: POST /sessions/reauth first (RecentAuthRequired)",
			),
		),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			resterrors.NewInvalidRequest(),
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Missing or wrong current password (field error on current_password), or refused new password (field error on password)",
			),
		),
		route.WithResponse(
			http.StatusTooManyRequests,
			resterrors.NewRateLimit(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "Too many attempts: Retry-After tells when to try again"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Change or set my password")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Changes the caller's password, proven by the current one. An account without a password (it signs in with an identity provider or a directory) sets a first one instead: no current_password, but a recent sign-in (RecentAuthRequired otherwise, see POST /sessions/reauth), and the user is told by mail. The new one follows the instance's password rules (auth.password.* settings; auth.password.min_length is public). The trusted browsers are forgotten. With sign_out_other_sessions, every other session of the user ends (reason password_changed); the current one stays. The web ticks it by default.",
		)),
	)
}

// checkPasswordProof checks that the caller may set the password: with the
// current one, or, for a first password, with a recent sign-in.
func (r *Resources) checkPasswordProof(loc i18n.Locale, in PatchMePasswordInput, first bool) error {
	if first {
		if !auth.RecentlyAuthenticated(&in.Session, time.Now()) {
			return resterrors.NewRecentAuthRequired()
		}
		return nil
	}
	if in.CurrentPassword == "" {
		e := resterrors.NewInvalidRequest()
		e.FieldError("current_password", loc.GetC("password error", "empty"))
		return e
	}
	ok, err := r.auth.CheckPassword(in.User, in.CurrentPassword)
	if err != nil {
		return err
	}
	if !ok {
		e := resterrors.NewInvalidRequest()
		e.FieldError("current_password", loc.GetC("password error", "wrong password"))
		return e
	}
	return nil
}

// passwordAddedMail tells a user, in the transaction that set it, that a
// first password was added to their account, when mailing is on.
func (r *Resources) passwordAddedMail(
	ctx context.Context,
	usr usersPkg.User,
	workspace types.NullIDV7,
	tx pgx.Tx,
) error {
	if !r.mailing.Enabled(ctx) {
		return nil
	}
	msg, err := mails.PasswordAdded(ctx, usr, workspace)
	if err != nil {
		return fmt.Errorf("failed to generate mail: %w", err)
	}
	if _, err = r.mailing.NewMail(ctx, msg, tx); err != nil {
		return fmt.Errorf("failed to send mail: %w", err)
	}
	return nil
}
