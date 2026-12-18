package workspaces

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// InvitationInterval is the least time between two invitations sent to a
// member.
const InvitationInterval = time.Hour

// ErrInvitationTooSoon is returned by [Instance.MarkInvited] when the
// member was sent an invitation less than [InvitationInterval] ago. It is
// an [*InvitationTooSoonError].
var ErrInvitationTooSoon = errors.New("an invitation was sent too recently")

// InvitationTooSoonError tells when the next invitation can be sent.
type InvitationTooSoonError struct {
	Next time.Time
}

// Error implements error.
func (e *InvitationTooSoonError) Error() string {
	return fmt.Sprintf("%s: next one from %s", ErrInvitationTooSoon, e.Next.Format(time.RFC3339))
}

// Unwrap returns [ErrInvitationTooSoon].
func (e *InvitationTooSoonError) Unwrap() error {
	return ErrInvitationTooSoon
}

// MarkInvited records that an invitation to set a password is sent to an
// active member now. Returns an [*InvitationTooSoonError] when one was
// sent less than [InvitationInterval] ago, and [ErrNotMember] when the user
// is not an active member. Call it in the transaction that sends the mail.
func (i *Instance) MarkInvited(ctx context.Context, workspace, user types.IDV7, tx ...pgx.Tx) error {
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	_, err := q.MarkUserWorkspaceInvited(ctx, &repository.MarkUserWorkspaceInvitedParams{
		User:      user,
		Workspace: workspace,
		Before:    time.Now().Add(-InvitationInterval),
	})
	if err == nil {
		return nil
	}
	if !db.IsErrNotFound(err) {
		i.logger.Warn("failed to mark member invited", zap.Error(err))
		return db.Error(err)
	}

	row, err := q.SelectUserWorkspaceInfos(ctx, &repository.SelectUserWorkspaceInfosParams{
		User:      user,
		Workspace: workspace,
	})
	if db.IsErrNotFound(err) {
		return ErrNotMember
	}
	if err != nil {
		i.logger.Warn("failed to read member invitation", zap.Error(err))
		return db.Error(err)
	}
	if !row.Active || !row.InvitedAt.Valid {
		return ErrNotMember
	}
	return &InvitationTooSoonError{Next: row.InvitedAt.Time.Add(InvitationInterval)}
}
