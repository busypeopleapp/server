package users

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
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

// HandleDeleteSessionsByID signs a user out of every session, in every
// workspace and outside any (ended_by_admin), by an instance admin: the
// caller's own current session stays. In one transaction, with an admin
// log entry and, when a session ended, a mail to the user.
func (r *Resources) HandleDeleteSessionsByID(ctx context.Context, in DeleteSessionsByIDInput) (route.Response, error) {
	usr, err := r.users.Get(ctx, in.ID)
	if errors.Is(err, usersPkg.ErrNoSuchUser) {
		return route.Response{}, resterrors.NewNotFound(locale.Get(ctx).Get("user does not exist"))
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read the user: %w", err)
	}
	admin := in.User.ID()
	var keep types.NullIDV7
	if in.ID == admin {
		keep = types.NewNullIDV7FromIDV7(&in.Session.ID)
	}

	ownTx, tx, err := db.EnsureTx(ctx, r.db, nil)
	if err != nil {
		return route.Response{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, r.logger)

	ended, err := r.auth.EndOtherSessions(ctx, in.ID, keep, auth.EndReasonEndedByAdmin, tx...)
	if err != nil {
		return route.Response{}, err
	}
	if _, err = r.adminLogs.Create(ctx, adminlogs.CreateParams{
		Admin:       &admin,
		Action:      repository.AdminLogActionUpdate,
		SubjectType: repository.AdminLogSubjectTypeUser,
		SubjectID:   in.ID.String(),
		Metadata:    map[string]string{"sessions": "ended", "count": strconv.Itoa(len(ended))},
	}, tx...); err != nil {
		return route.Response{}, fmt.Errorf("failed to create admin log entry: %w", err)
	}
	if len(ended) > 0 && in.ID != admin {
		if err = r.sessionsEndedMail(ctx, usr, tx[0]); err != nil {
			return route.Response{}, err
		}
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return route.Response{}, err
	}
	r.auth.ForgetSessions(ctx, ended)
	return route.Response{StatusCode: http.StatusOK, Response: EndedSessionsOutput{Ended: len(ended)}}, nil
}

// RegisterDeleteSessionsByIDRoute registers DELETE /users/{user_id}/sessions.
func (r *Resources) RegisterDeleteSessionsByIDRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodDelete, "/{user_id}/sessions", r.HandleDeleteSessionsByID,
		route.WithResponse(http.StatusOK, &EndedSessionsOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Sessions ended")),
		route.WithResponse(
			http.StatusNotFound,
			resterrors.NewNotFound(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "User does not exist"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Sign a user out")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Ends every session of a user, in every workspace and outside any, by an instance admin; the caller's own current session stays. Each device is told why: ended_by_admin in a 401 SessionEnded, and its realtime sockets close with 4401. The user gets a mail when a session ended, and the admin logs keep the action.",
		)),
	)
}

// sessionsEndedMail tells a user, in the transaction that signed them out,
// that an instance admin did, when mailing is on.
func (r *Resources) sessionsEndedMail(ctx context.Context, usr usersPkg.User, tx pgx.Tx) error {
	if !r.mailing.Enabled(ctx) {
		return nil
	}
	msg, err := mails.SessionsEndedByAdmin(ctx, usr, types.NullIDV7{})
	if err != nil {
		return fmt.Errorf("failed to generate mail: %w", err)
	}
	if _, err = r.mailing.NewMail(ctx, msg, tx); err != nil {
		return fmt.Errorf("failed to send mail: %w", err)
	}
	return nil
}
