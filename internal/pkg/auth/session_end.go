package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ErrSessionNotFound is returned when ending a session that is not an
// active session of the user.
var ErrSessionNotFound = errors.New("no such session")

// SessionEndedError is returned by [I.ParseToken] for a session that was
// ended, with why. A session that only expired gives [ErrTokenDate].
type SessionEndedError struct {
	Reason EndReason
}

// Error implements [error].
func (e *SessionEndedError) Error() string {
	return fmt.Sprintf("session ended: %s", e.Reason)
}

// ListUserSessions lists a page of the active sessions of a user, in every
// workspace and outside any: `current` first, then the most recently used.
// It also gives how many active sessions the user has.
func (i *I) ListUserSessions(
	ctx context.Context,
	user, current types.IDV7,
	offset, limit int32,
) ([]*repository.SelectSessionsActiveByUserRow, int64, error) {
	q := i.db.Read().GetRepository()
	total, err := q.CountSessionsActiveByUser(ctx, user)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to count the sessions: %w", err)
	}
	if total == 0 || int64(offset) >= total {
		return nil, total, nil
	}
	rows, err := q.SelectSessionsActiveByUser(ctx, &repository.SelectSessionsActiveByUserParams{
		User: user, Current: current, Lim: limit, Off: offset,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("failed to list the sessions: %w", err)
	}
	return rows, total, nil
}

// EndUserSession ends one active session of a user, with why. A session
// that is not one of the user's active sessions gives [ErrSessionNotFound].
//
// With a transaction, call [I.ForgetSessions] once it is committed.
func (i *I) EndUserSession(
	ctx context.Context,
	user, session types.IDV7,
	reason EndReason,
	tx ...pgx.Tx,
) error {
	id, err := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...).
		UpdateSessionEndedForUser(ctx, &repository.UpdateSessionEndedForUserParams{
			ID: session, User: user, EndReason: reason.String(),
		})
	if db.IsErrNotFound(err) {
		return ErrSessionNotFound
	}
	if err != nil {
		return fmt.Errorf("failed to end a session: %w", err)
	}
	return i.endedSessions(ctx, user, []types.IDV7{id}, reason, tx...)
}

// EndOtherSessions ends every active session of a user but `keep`, every
// one when `keep` is null, with why, and returns the ended ones.
//
// With a transaction, call [I.ForgetSessions] with them once it is
// committed: until then, the cache may still hold them as active.
func (i *I) EndOtherSessions(
	ctx context.Context,
	user types.IDV7,
	keep types.NullIDV7,
	reason EndReason,
	tx ...pgx.Tx,
) ([]types.IDV7, error) {
	return i.endSessions(ctx, &repository.UpdateSessionsEndedForUserParams{
		User: user, EndReason: reason.String(), Keep: keep,
	}, reason, tx...)
}

// EndWorkspaceSessions ends the active sessions a user opened in a
// workspace but `keep` (none kept when null), with why, and returns the
// ended ones: their sessions in other workspaces and outside any stay.
//
// With a transaction, call [I.ForgetSessions] with them once it is
// committed.
func (i *I) EndWorkspaceSessions(
	ctx context.Context,
	user, workspace types.IDV7,
	keep types.NullIDV7,
	reason EndReason,
	tx ...pgx.Tx,
) ([]types.IDV7, error) {
	return i.endSessions(ctx, &repository.UpdateSessionsEndedForUserParams{
		User: user, EndReason: reason.String(), Keep: keep, Workspace: types.NewNullIDV7FromIDV7(&workspace),
	}, reason, tx...)
}

// ForgetSessions drops ended sessions from the cache, so the next request
// with them reads why they ended. The end methods do it themselves when
// they run outside a transaction.
func (i *I) ForgetSessions(ctx context.Context, sessions []types.IDV7) {
	for _, id := range sessions {
		i.cache.Delete(ctx, getSessionCacheKey(id))
	}
}

// endSessions ends the sessions the params select and follows their end.
func (i *I) endSessions(
	ctx context.Context,
	params *repository.UpdateSessionsEndedForUserParams,
	reason EndReason,
	tx ...pgx.Tx,
) ([]types.IDV7, error) {
	ids, err := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...).
		UpdateSessionsEndedForUser(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("failed to end sessions: %w", err)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	if err = i.endedSessions(ctx, params.User, ids, reason, tx...); err != nil {
		return nil, err
	}
	return ids, nil
}

// endedSessions follows the end of sessions: the message for their
// sockets and the user's sessions list, in the transaction's outbox when
// there is one, the cache when there is none, and the metric.
func (i *I) endedSessions(
	ctx context.Context,
	user types.IDV7,
	sessions []types.IDV7,
	reason EndReason,
	tx ...pgx.Tx,
) error {
	if _, err := i.broker.Publish(ctx, broker.ChannelNormal,
		messages.NewSessionsEnded(user, sessions, reason.String()), publishOptions(tx)...); err != nil {
		return fmt.Errorf("failed to publish the end of sessions: %w", err)
	}
	if len(tx) == 0 {
		i.ForgetSessions(ctx, sessions)
	}
	SessionsEndedTotal.Add(float64(len(sessions)), reason.String())
	return nil
}

// publishOptions publishes in a transaction when there is one.
func publishOptions(tx []pgx.Tx) []broker.PublishOption {
	if len(tx) > 0 && tx[0] != nil {
		return []broker.PublishOption{broker.WithTX(tx[0])}
	}
	return nil
}
