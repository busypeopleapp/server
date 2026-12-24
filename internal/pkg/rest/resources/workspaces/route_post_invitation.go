package workspaces

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"time"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/invitations"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	module "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandlePostInvitation sends a member who never set a password their
// invitation again, at most once per [module.InvitationInterval]. The
// still valid activation link is reused, so earlier mails keep working.
// When the instance has mailing disabled, no mail is sent: the response
// carries the link to give them.
func (r *Resources) HandlePostInvitation(ctx context.Context, in MemberInput) (route.Response, error) {
	return r.resendInvitation(ctx, in.Workspace, in.UserID, in.Session.User)
}

// HandlePostAdminInvitation sends the invitation of a member of any
// workspace again, for an instance admin: see [Resources.HandlePostInvitation].
func (r *Resources) HandlePostAdminInvitation(ctx context.Context, in AdminInvitationInput) (route.Response, error) {
	ws, err := r.ws.Get(ctx, in.WorkspaceID)
	if errors.Is(err, module.ErrNoSuchWorkspace) {
		return route.Response{}, resterrors.NewNotFound(locale.Get(ctx).Get("Workspace does not exist or is disabled"))
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to get workspace: %w", err)
	}
	return r.resendInvitation(ctx, ws, in.UserID, in.Session.User)
}

// RegisterPostInvitationRoute registers POST /members/{user_id}/invitation.
func (r *Resources) RegisterPostInvitationRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s, ResourceID, http.MethodPost, "/members/{user_id}/invitation",
		r.HandlePostInvitation,
		route.WithResponse(http.StatusOK, &InvitationOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Invitation sent, or link to give when mailing is disabled")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Not a member of the workspace")),
		route.WithResponse(
			http.StatusConflict,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The member already chose a password (Conflict), or is an integration's bot (ManagedByIntegration)",
			),
		),
		route.WithResponse(http.StatusTooManyRequests, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "An invitation was sent less than an hour ago")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Resend invitation")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Send again the invitation to choose a password to a member who never set one, at most once an hour; the link of earlier invitations keeps working while valid. When the instance has mailing disabled, no mail is sent and the response carries the link to give them.",
		)),
	)
}

// RegisterPostAdminInvitationRoute registers
// POST /admin/{id}/members/{user_id}/invitation.
func (r *Resources) RegisterPostAdminInvitationRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s, ResourceID, http.MethodPost, "/admin/{id}/members/{user_id}/invitation",
		r.HandlePostAdminInvitation,
		route.WithResponse(http.StatusOK, &InvitationOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Invitation sent, or link to give when mailing is disabled")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such workspace, or not a member of it")),
		route.WithResponse(
			http.StatusConflict,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The member already chose a password (Conflict), or is an integration's bot (ManagedByIntegration)",
			),
		),
		route.WithResponse(http.StatusTooManyRequests, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "An invitation was sent less than an hour ago")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Resend invitation (instance admin)")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Instance admin: send again the invitation to choose a password to a member of any workspace who never set one, at most once an hour; the link of earlier invitations keeps working while valid. When the instance has mailing disabled, no mail is sent and the response carries the link to give them.",
		)),
	)
}

// resendInvitation sends a member of ws their invitation again, or gives
// the link when the instance has mailing disabled.
func (r *Resources) resendInvitation(
	ctx context.Context,
	ws module.Workspace,
	user, inviter types.IDV7,
) (route.Response, error) {
	loc := locale.Get(ctx)

	m, err := r.ws.GetMember(ctx, ws.ID(), user)
	if errors.Is(err, module.ErrNotMember) || (err == nil && m.Removed) {
		return route.Response{}, resterrors.NewNotFound(loc.Get("user is not a member of this workspace"))
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read the member: %w", err)
	}
	if m.Bot {
		return route.Response{}, resterrors.NewManagedByIntegration()
	}
	if m.HasPassword {
		return route.Response{}, resterrors.NewConflict(loc.Get("this member already chose a password"))
	}
	usr, err := r.users.Get(ctx, user)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to get user: %w", err)
	}

	ownTx, tx, err := db.EnsureTx(ctx, r.db, nil)
	if err != nil {
		return route.Response{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, r.logger)

	mailing := r.mailing.Enabled(ctx)
	if mailing {
		var tooSoon *module.InvitationTooSoonError
		err = r.ws.MarkInvited(ctx, ws.ID(), user, tx...)
		switch {
		case errors.As(err, &tooSoon):
			return route.Response{}, r.invitationTooSoon(ctx, ws.ID(), inviter, tooSoon.Next)
		case err != nil:
			return route.Response{}, fmt.Errorf("failed to record the invitation: %w", err)
		}
	}

	var projectNames []string
	if mailing {
		if projectNames, err = r.memberProjects(ctx, ws.ID(), user); err != nil {
			return route.Response{}, err
		}
	}
	link, err := r.invitations.Invite(ctx, invitations.Params{
		Workspace: ws, User: usr, Inviter: inviter, Projects: projectNames, Mail: mailing,
	}, tx[0])
	if err != nil {
		return route.Response{}, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return route.Response{}, err
	}
	return route.Response{StatusCode: http.StatusOK, Response: InvitationOutput{ActivationLink: link}}, nil
}

// invitationTooSoon tells `inviter` when the next invitation can be sent,
// in their time zone (else the workspace's), named: a profile often has
// none, and the workspace's is UTC until set. `retry_in` lets apps show it
// on the clock of the device.
func (r *Resources) invitationTooSoon(ctx context.Context, workspace, inviter types.IDV7, next time.Time) error {
	loc := locale.Get(ctx)
	usr, err := r.users.Get(ctx, inviter)
	if err != nil {
		return fmt.Errorf("failed to get user: %w", err)
	}
	zone, err := r.workHours.Location(ctx, workspace, usr.TimeZone())
	if err != nil {
		return fmt.Errorf("failed to read the time zone: %w", err)
	}
	// @gettext:%s is a date and time, with its time zone
	return resterrors.NewRateLimit(loc.Get(
		"an invitation can be sent once an hour: next one from %s",
		i18n.FormatDateIn(loc, next, loc.LongDateTime(), zone),
	)).WithRetryIn(max(0, int(math.Ceil(time.Until(next).Seconds()))))
}

// memberProjects are the names of a member's projects in the workspace
// that are not archived, for their invitation.
func (r *Resources) memberProjects(ctx context.Context, workspace, user types.IDV7) ([]string, error) {
	list, err := r.projects.GetUserProjectsInWorkspace(ctx, user, workspace)
	if err != nil {
		return nil, fmt.Errorf("failed to list the member's projects: %w", err)
	}
	names := make([]string, 0, len(list))
	for _, p := range list {
		if p.ArchivedAt() == nil {
			names = append(names, p.Name())
		}
	}
	return names, nil
}
