package guests

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// How many mails telling changes of events one address gets from a workspace
// in a day, beyond its invitations: cancellations still get through once
// the others are held.
const (
	MaxChangeMails       = 50
	MaxCancellationMails = 100
)

// LimitError is returned when an invitation would pass a sending limit of
// the day.
type LimitError struct {
	// Workspace tells the limit reached is the whole workspace's, not the
	// member's own.
	Workspace bool
	// Limit is how many people may be invited in a day.
	Limit uint32
}

// Error tells which limit is reached.
func (e *LimitError) Error() string {
	who := "member"
	if e.Workspace {
		who = "workspace"
	}
	return fmt.Sprintf("too many people invited by email today: at most %d per %s", e.Limit, who)
}

// CountInvitations counts `n` more people a member invites by email today,
// in the transaction of the invitation: [LimitError] when it passes their
// limit or the workspace's. Events, pages and calls share one count.
func (i *Instance) CountInvitations(ctx context.Context, tx pgx.Tx, workspace, user types.IDV7, n int) error {
	if n <= 0 {
		return nil
	}
	member, err := i.settings.GetUint32(ctx, SettingsCategory, SettingsMemberLimit)
	if err != nil {
		return fmt.Errorf("failed to read the daily invitations per member: %w", err)
	}
	all, err := i.settings.GetUint32(ctx, SettingsCategory, SettingsWorkspaceLimit)
	if err != nil {
		return fmt.Errorf("failed to read the daily invitations per workspace: %w", err)
	}
	q := i.db.Write().GetRepository().WithTx(tx)
	if err = q.LockGuestInvitations(ctx, workspace); err != nil {
		return i.dbErr("lock the invitations of a workspace", err)
	}
	sent, err := q.CountGuestInvitations(ctx, &repository.CountGuestInvitationsParams{
		Workspace: workspace, UserID: user,
	})
	if err != nil {
		return i.dbErr("count the invitations of the day", err)
	}
	switch {
	case sent.Member+int64(n) > int64(member):
		return &LimitError{Limit: member}
	case sent.Workspace+int64(n) > int64(all):
		return &LimitError{Workspace: true, Limit: all}
	}
	if err = q.AddGuestInvitations(ctx, &repository.AddGuestInvitationsParams{
		Workspace: workspace, UserID: user, Sent: int32(n),
	}); err != nil {
		return i.dbErr("count invitations", err)
	}
	return nil
}

// CountMails counts a mail telling a change of an event (or its
// cancellation) to each of `emails` today, in the transaction of the
// change, and returns those to send it to: the others got too many
// ([MaxChangeMails], [MaxCancellationMails]). Changes do not count in the
// sending limits, so that nothing else keeps them from flooding someone.
func (i *Instance) CountMails(
	ctx context.Context,
	tx pgx.Tx,
	workspace types.IDV7,
	emails []string,
	cancelled bool,
) (map[string]bool, error) {
	limit := int32(MaxChangeMails)
	if cancelled {
		limit = MaxCancellationMails
	}
	allowed, err := i.db.Write().GetRepository().WithTx(tx).CountGuestMails(ctx, &repository.CountGuestMailsParams{
		Workspace: workspace, Emails: emails, MaxSent: limit,
	})
	if err != nil {
		return nil, i.dbErr("count the mails of a change", err)
	}
	out := make(map[string]bool, len(allowed))
	for _, e := range allowed {
		out[e] = true
	}
	if held := len(emails) - len(out); held > 0 {
		InvitationsHeldTotal.Add(float64(held))
		i.logger.Warn("held mails to people told of too many changes today", zap.Int("count", held),
			zap.Stringer("workspace", workspace))
	}
	return out, nil
}

// dbErr logs a database failure and returns [db.Error].
func (i *Instance) dbErr(what string, err error) error {
	i.logger.Warn("failed to "+what, zap.Error(err))
	return db.Error(err)
}
