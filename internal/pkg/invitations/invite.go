package invitations

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// Params are the parameters of [Instance.Invite].
type Params struct {
	Workspace workspaces.Workspace
	User      users.User // User is who is invited, without a password yet.
	Inviter   types.IDV7
	Projects  []string // Projects are the names of the projects they join.
	// Mail sends the invitation by mail: whether the instance has mailing
	// enabled, read once by the caller, which records the invitation sent.
	Mail bool
}

// Invite mails an invitation to choose a password to a member without one
// or, without mail, returns the link to give them. The still valid token
// is reused, so earlier invitations keep working.
func (i *Instance) Invite(ctx context.Context, p Params, tx pgx.Tx) (string, error) {
	if p.Mail {
		inviter, inviterZone := i.inviter(ctx, p.Workspace, p.Inviter, tx)
		zone, err := i.workHours.LocationOr(ctx, p.Workspace.ID(), p.User.TimeZone(), inviterZone)
		if err != nil {
			return "", fmt.Errorf("failed to read the time zone: %w", err)
		}
		msg, err := mails.WorkspaceInvitation(ctx, i.auth, p.User, p.Workspace, mails.Invitation{
			Inviter: inviter, Projects: p.Projects, Zone: zone,
		}, tx)
		if err != nil {
			return "", fmt.Errorf("failed to build invitation mail: %w", err)
		}
		if _, err = i.mailing.NewMail(ctx, msg, tx); err != nil {
			return "", fmt.Errorf("failed to send invitation mail: %w", err)
		}
		return "", nil
	}

	tok, _, err := i.auth.GetValidOneTimeToken(ctx, p.User.ID(), mails.ActivateOTTUsage, tx)
	if err != nil {
		return "", fmt.Errorf("failed to get activation token: %w", err)
	}
	base, err := p.Workspace.URL(ctx)
	if err != nil {
		return "", fmt.Errorf("failed to get workspace URL: %w", err)
	}
	return base + mails.ActivationPath(tok, p.User.Locale()), nil
}

// inviter is how an invitation names who sent it: their name in the
// workspace (their nickname only when the workspace uses them), else
// their email; with their profile's time zone, nil without one. Both are
// empty when they cannot be read.
func (i *Instance) inviter(
	ctx context.Context,
	ws workspaces.Workspace,
	inviter types.IDV7,
	tx pgx.Tx,
) (string, *string) {
	u, err := i.users.Get(ctx, inviter, tx)
	if err != nil {
		return "", nil
	}
	names, err := u.GetNames(ctx, ws.NullID(), tx)
	if err != nil {
		return u.Email(), u.TimeZone()
	}
	nicknames, err := i.wsSettings.Bool(ctx, ws.ID(), workspacesettings.UseNicknames)
	if err != nil {
		nicknames = true
	}
	return names.DisplayName(u.Email(), nicknames), u.TimeZone()
}
