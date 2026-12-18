package workspaces

import (
	"context"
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
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleDeleteMemberSessions signs a member out of the sessions they
// opened in the session workspace (ended_by_admin), by one of its admins:
// their sessions in other workspaces and outside any stay, and so does the
// caller's own current session. In one transaction, with an admin log
// entry and, when a session ended, a mail to the member.
func (r *Resources) HandleDeleteMemberSessions(ctx context.Context, in MemberInput) (route.Response, error) {
	if err := r.refuseBot(ctx, in.UserID); err != nil {
		return route.Response{}, err
	}
	member, err := r.ws.IsMember(ctx, in.WorkspaceID, in.UserID)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to check membership: %w", err)
	}
	if !member {
		return route.Response{}, resterrors.NewNotFound(locale.Get(ctx).Get("member does not exist"))
	}

	ownTx, tx, err := db.EnsureTx(ctx, r.db, nil)
	if err != nil {
		return route.Response{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, r.logger)

	admin := in.Session.User
	// Signing oneself out keeps the current session.
	var keep types.NullIDV7
	if in.UserID == admin {
		keep = types.NewNullIDV7FromIDV7(&in.Session.ID)
	}
	ended, err := r.auth.EndWorkspaceSessions(ctx, in.UserID, in.WorkspaceID, keep, auth.EndReasonEndedByAdmin, tx...)
	if err != nil {
		return route.Response{}, err
	}
	if _, err = r.adminLogs.Create(ctx, adminlogs.CreateParams{
		Admin:       &admin,
		Action:      repository.AdminLogActionUpdate,
		SubjectType: repository.AdminLogSubjectTypeWorkspaceMembers,
		SubjectID:   in.WorkspaceID.String(),
		Metadata: map[string]string{
			"user": in.UserID.String(), "sessions": "ended", "count": strconv.Itoa(len(ended)),
		},
	}, tx...); err != nil {
		return route.Response{}, fmt.Errorf("failed to create admin log entry: %w", err)
	}
	if len(ended) > 0 && in.UserID != admin {
		if err = r.memberSessionsEndedMail(ctx, in.UserID, in.WorkspaceID, tx[0]); err != nil {
			return route.Response{}, err
		}
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return route.Response{}, err
	}
	r.auth.ForgetSessions(ctx, ended)
	return route.Response{StatusCode: http.StatusOK, Response: EndedSessionsOutput{Ended: len(ended)}}, nil
}

// RegisterDeleteMemberSessionsRoute registers DELETE /members/{user_id}/sessions.
func (r *Resources) RegisterDeleteMemberSessionsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodDelete, "/members/{user_id}/sessions", r.HandleDeleteMemberSessions,
		route.WithResponse(http.StatusOK, &EndedSessionsOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Sessions ended")),
		route.WithResponse(
			http.StatusNotFound,
			resterrors.NewNotFound(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "Not a member of the workspace"),
		),
		managedByIntegrationResponse(),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Sign a member out")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Ends the sessions a member opened in the workspace, by one of its admins; their sessions in other workspaces and outside any stay, and so does the caller's own current session. Each device is told why: ended_by_admin in a 401 SessionEnded, and its realtime sockets close with 4401. The member gets a mail when a session ended, and the admin logs keep the action.",
		)),
	)
}

// memberSessionsEndedMail tells a member, in the transaction that signed
// them out, that an admin of the workspace did, when mailing is on.
func (r *Resources) memberSessionsEndedMail(ctx context.Context, user, workspace types.IDV7, tx pgx.Tx) error {
	if !r.mailing.Enabled(ctx) {
		return nil
	}
	usr, err := r.users.Get(ctx, user, tx)
	if err != nil {
		return fmt.Errorf("failed to read the member: %w", err)
	}
	msg, err := mails.SessionsEndedByAdmin(ctx, usr, types.NewNullIDV7FromIDV7(&workspace))
	if err != nil {
		return fmt.Errorf("failed to generate mail: %w", err)
	}
	if _, err = r.mailing.NewMail(ctx, msg, tx); err != nil {
		return fmt.Errorf("failed to send mail: %w", err)
	}
	return nil
}
