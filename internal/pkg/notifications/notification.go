package notifications

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// Notification is something that happened which concerns a member.
type Notification struct {
	ID        types.IDV7
	Workspace types.IDV7
	User      types.IDV7
	// Kind is what happened, as `<domain>.<what>` (`document.mention`).
	Kind string
	// Data is what it concerns, as identifiers.
	Data json.RawMessage
	// Actor is who did it, when someone did.
	Actor     types.NullIDV7
	CreatedAt time.Time
	ReadAt    *time.Time
}

// NotifyParams describes a notification of members.
type NotifyParams struct {
	Workspace types.IDV7
	// Users are who to notify; the actor is left out.
	Users []types.IDV7
	Kind  string
	// Data is what it concerns, as identifiers (JSON, an object).
	Data json.RawMessage
	// Key, when set, notifies each user once under it: a user already
	// notified under the key is left out.
	Key   string
	Actor *types.IDV7
	// Refresh, with a Key, refreshes the notification a user already got
	// under it instead of leaving them out: its new data and actor, now,
	// unread and not emailed. One notification per key, always up to date
	// (a reviewer's latest decision on a version).
	Refresh bool
}

// ListParams pages a member's notifications.
type ListParams struct {
	Workspace  types.IDV7
	User       types.IDV7
	UnreadOnly bool
	Limit      int32
	Offset     int32
}

// Notify notifies members, in the caller's transaction, and tells their
// clients live once it commits. Returns who was notified.
func (i *Instance) Notify(ctx context.Context, tx pgx.Tx, params NotifyParams) ([]types.IDV7, error) {
	users := slices.DeleteFunc(slices.Clone(params.Users), func(u types.IDV7) bool {
		return params.Actor != nil && u == *params.Actor
	})
	slices.SortFunc(users, func(a, b types.IDV7) int { return strings.Compare(a.String(), b.String()) })
	users = slices.Compact(users)
	if len(users) == 0 {
		return nil, nil
	}
	data := params.Data
	if len(data) == 0 {
		data = json.RawMessage(`{}`)
	}
	notified, err := i.insert(ctx, tx, params, users, data)
	if err != nil {
		return nil, err
	}
	if len(notified) == 0 {
		return nil, nil
	}
	if _, err = i.broker.Publish(ctx, broker.ChannelNotifications,
		messages.NewNotificationCreated(params.Workspace, notified, params.Kind),
		broker.WithTX(tx),
		broker.WithRoutingKey(params.Workspace.String()),
	); err != nil {
		return nil, fmt.Errorf("failed to publish a live notification: %w", err)
	}
	NotificationsCreatedTotal.Add(float64(len(notified)), params.Kind)
	return notified, nil
}

// List returns a member's notifications in a workspace, newest first, with
// their total.
func (i *Instance) List(ctx context.Context, params ListParams) ([]Notification, int64, error) {
	rows, err := i.db.Read().GetRepository().SelectNotifications(ctx, &repository.SelectNotificationsParams{
		UserID:     params.User,
		Workspace:  params.Workspace,
		UnreadOnly: params.UnreadOnly,
		MaxRows:    params.Limit,
		SkipRows:   params.Offset,
	})
	if err != nil {
		i.logger.Warn("failed to list notifications", zap.Error(err))
		return nil, 0, db.Error(err)
	}
	var total int64
	if len(rows) > 0 {
		total = rows[0].FullCount
	}
	return slicesteroid.Map(rows, func(r *repository.SelectNotificationsRow) Notification {
		return Notification{
			ID: r.ID, Workspace: r.Workspace, User: r.User, Kind: r.Kind, Data: r.Data, Actor: r.Actor,
			CreatedAt: r.CreatedAt, ReadAt: db.ToTimePTR(r.ReadAt),
		}
	}), total, nil
}

// UnreadCount counts a member's unread notifications in a workspace.
func (i *Instance) UnreadCount(ctx context.Context, workspace, user types.IDV7) (int64, error) {
	n, err := i.db.Read().GetRepository().CountUnreadNotifications(ctx,
		&repository.CountUnreadNotificationsParams{UserID: user, Workspace: workspace})
	if err != nil {
		i.logger.Warn("failed to count unread notifications", zap.Error(err))
		return 0, db.Error(err)
	}
	return n, nil
}

// MarkRead marks a member's notifications read: some, or all when ids is
// empty, and tells their other devices live when any changed. Returns how
// many changed.
func (i *Instance) MarkRead(ctx context.Context, workspace, user types.IDV7, ids []types.IDV7) (int64, error) {
	if ids == nil {
		ids = []types.IDV7{}
	}
	ownTx, tx, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return 0, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	n, err := repository.New(tx[0]).MarkNotificationsRead(ctx, &repository.MarkNotificationsReadParams{
		UserID: user, Workspace: workspace, Ids: ids,
	})
	if err != nil {
		i.logger.Warn("failed to mark notifications read", zap.Error(err))
		return 0, db.Error(err)
	}
	if n == 0 {
		return 0, nil
	}
	if _, err = i.broker.Publish(ctx, broker.ChannelNotifications,
		&messages.NotificationsRead{WorkspaceID: workspace, UserID: user, IDs: ids},
		broker.WithTX(tx[0]),
		broker.WithRoutingKey(workspace.String()),
	); err != nil {
		return 0, fmt.Errorf("failed to publish the notifications read: %w", err)
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return 0, err
	}
	return n, nil
}

// insert stores notifications, refreshing those a user already got under
// the key with Refresh; returns who was notified.
func (i *Instance) insert(
	ctx context.Context,
	tx pgx.Tx,
	params NotifyParams,
	users []types.IDV7,
	data json.RawMessage,
) ([]types.IDV7, error) {
	q := repository.New(tx)
	if params.Refresh && params.Key != "" {
		rows, err := q.UpsertNotifications(ctx, &repository.UpsertNotificationsParams{
			Workspace: params.Workspace, Kind: params.Kind, Data: data, DedupeKey: params.Key,
			Actor: types.NewNullIDV7FromIDV7(params.Actor), Users: users,
		})
		if err != nil {
			i.logger.Warn("failed to notify", zap.Error(err))
			return nil, db.Error(err)
		}
		return slicesteroid.Map(rows, func(r *repository.UpsertNotificationsRow) types.IDV7 { return r.User }), nil
	}
	rows, err := q.InsertNotifications(ctx, &repository.InsertNotificationsParams{
		Workspace: params.Workspace,
		Kind:      params.Kind,
		Data:      data,
		DedupeKey: db.NullString(params.Key),
		Actor:     types.NewNullIDV7FromIDV7(params.Actor),
		Users:     users,
	})
	if err != nil {
		i.logger.Warn("failed to notify", zap.Error(err))
		return nil, db.Error(err)
	}
	return slicesteroid.Map(rows, func(r *repository.InsertNotificationsRow) types.IDV7 { return r.User }), nil
}
