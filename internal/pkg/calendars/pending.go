package calendars

import (
	"context"
	"errors"
	"time"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// PendingInvitations counts the events and series a user is invited to
// and has not answered (needs_action), not cancelled, with an occurrence
// from 180 days back to 366 days ahead of `now`: each once, as
// [Instance.Invitations] lists them. 0 when the workspace has no
// calendars. One query.
func (i *Instance) PendingInvitations(ctx context.Context, workspace, user types.IDV7, now time.Time) (int64, error) {
	if err := i.requireEnabled(ctx, workspace); errors.Is(err, ErrDisabled) {
		return 0, nil
	} else if err != nil {
		return 0, err
	}
	n, err := i.db.Read().GetRepository().CountPendingInvitations(ctx, &repository.CountPendingInvitationsParams{
		Workspace: workspace, UserID: user,
		RangeFrom: now.Add(-pendingInvitationsBack), RangeTo: now.Add(pendingInvitationsAhead),
	})
	if err != nil {
		return 0, i.dbErr("count pending invitations", err)
	}
	return n, nil
}

// Window of the invitations [Instance.PendingInvitations] counts, around
// now.
const (
	pendingInvitationsBack  = 180 * 24 * time.Hour
	pendingInvitationsAhead = MaxRange
)
