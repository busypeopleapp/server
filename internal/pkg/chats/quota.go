package chats

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrQuota is returned when the workspace reached its message quota.
	ErrQuota = errors.New("message quota reached")
	// ErrCallQuota is returned when the workspace used up the monthly call
	// hours of its quota.
	ErrCallQuota = errors.New("call quota reached")
)

// MessageCountTTL is how long an instance trusts a workspace's message
// count before counting again. Within it, a workspace may exceed its quota
// slightly: there is no hot counter row to lock on every message.
const MessageCountTTL = 30 * time.Second

// MonthStart is the start of the calendar month (UTC) of `t`, when the
// monthly call hours start over.
func MonthStart(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// messageCount is a cached count of a workspace's messages.
type messageCount struct {
	count int64
	at    time.Time
}

// checkMessagesQuota refuses a message when the workspace has a quota with
// a message limit and reached it. A workspace without quota, or whose quota
// was deleted, has no limit.
func (i *Instance) checkMessagesQuota(ctx context.Context, workspace types.IDV7) error {
	q, err := i.workspaceQuota(ctx, workspace)
	if err != nil || q == nil {
		return err
	}
	limit := q.Messages()
	if limit == nil {
		return nil
	}
	count, err := i.messageCount(ctx, workspace)
	if err != nil {
		return err
	}
	if count >= *limit {
		return ErrQuota
	}
	return nil
}

// callSizeLimit is the most people in a call of a workspace: its setting,
// lowered to its quota's call_participants.
func (i *Instance) callSizeLimit(ctx context.Context, workspace types.IDV7) (int64, error) {
	limit, err := i.workspaceSettings.Int(ctx, workspace, WorkspaceCallMaxParticipants)
	if err != nil {
		return 0, fmt.Errorf("failed to read the call size limit: %w", err)
	}
	q, err := i.workspaceQuota(ctx, workspace)
	if err != nil {
		return 0, err
	}
	if q != nil && q.CallParticipants() != nil {
		limit = min(limit, int64(*q.CallParticipants()))
	}
	return limit, nil
}

// callBudget is the call time a workspace has left this month, and its
// calls going on, which share it.
type callBudget struct {
	left    time.Duration
	ongoing int64
}

// checkCallQuota refuses a call when the workspace used up the monthly call
// hours of its quota.
func (i *Instance) checkCallQuota(ctx context.Context, workspace types.IDV7) error {
	b, err := i.callTimeLeft(ctx, workspace, time.Now())
	if err != nil {
		return err
	}
	if b != nil && b.left <= 0 {
		return ErrCallQuota
	}
	return nil
}

// callTimeLeft is what is left of the workspace's monthly call hours; nil
// when its quota does not limit them.
func (i *Instance) callTimeLeft(ctx context.Context, workspace types.IDV7, now time.Time) (*callBudget, error) {
	q, err := i.workspaceQuota(ctx, workspace)
	if err != nil || q == nil || q.CallHours() == nil {
		return nil, err
	}
	usage, err := i.callUsage(ctx, workspace, now)
	if err != nil {
		return nil, err
	}
	limit := time.Duration(*q.CallHours()) * time.Hour
	return &callBudget{left: limit - time.Duration(usage.UsedS)*time.Second, ongoing: usage.Ongoing}, nil
}

// MessagesCount is the number of messages of a workspace, as its plan's
// messages quota counts them (cached for [MessageCountTTL]).
func (i *Instance) MessagesCount(ctx context.Context, workspace types.IDV7) (int64, error) {
	return i.messageCount(ctx, workspace)
}

// CallTimeUsed is the call time a workspace used in the calendar month
// (UTC) of `now`, as its plan's call hours count it, calls going on
// included.
func (i *Instance) CallTimeUsed(ctx context.Context, workspace types.IDV7, now time.Time) (time.Duration, error) {
	usage, err := i.callUsage(ctx, workspace, now)
	if err != nil {
		return 0, err
	}
	return time.Duration(usage.UsedS) * time.Second, nil
}

// callUsage sums the call time of a workspace this month, and counts its
// calls going on.
func (i *Instance) callUsage(
	ctx context.Context,
	workspace types.IDV7,
	now time.Time,
) (*repository.SelectWorkspaceCallUsageRow, error) {
	since := MonthStart(now)
	usage, err := i.db.Read().GetRepository().SelectWorkspaceCallUsage(ctx, &repository.SelectWorkspaceCallUsageParams{
		Workspace: workspace, Now: now, Since: since, StartedAfter: since.Add(-CallMaxDuration),
	})
	if err != nil {
		i.logger.Warn("failed to sum the workspace's call time", zap.Error(err))
		return nil, db.Error(err)
	}
	return usage, nil
}

// callEnd is when the SFU ends a call's room for the workspace's call
// hours: what is left, shared evenly with its other calls going on; nil
// without a limit. The sweep ends calls past the limit anyway, should
// another call end later than its share.
func (b *callBudget) callEnd(now time.Time) *time.Time {
	if b == nil {
		return nil
	}
	share := max(b.left, 0) / time.Duration(max(b.ongoing, 1))
	return new(now.Add(share))
}

// endOverQuotaCalls ends, in the sweep's transaction, the calls of
// workspaces that used up their monthly call hours.
func (i *Instance) endOverQuotaCalls(ctx context.Context, tx pgx.Tx, now time.Time) (int, error) {
	since := MonthStart(now)
	rows, err := i.db.Write().GetRepository().WithTx(tx).SelectOverQuotaChatCalls(ctx,
		&repository.SelectOverQuotaChatCallsParams{
			Now: now, Since: since, StartedAfter: since.Add(-CallMaxDuration), MaxRows: staleCallsBatch,
		})
	if err != nil {
		i.logger.Warn("failed to look up the calls out of call hours", zap.Error(err))
		return 0, db.Error(err)
	}
	for _, r := range rows {
		if err = i.endCallBySystem(ctx, []pgx.Tx{tx}, r.Workspace, r.ID, repository.ChatCallEndQuota); err != nil {
			return 0, err
		}
	}
	return len(rows), nil
}

// workspaceQuota is the quota of a workspace; nil without one, or when
// its quota was deleted.
func (i *Instance) workspaceQuota(ctx context.Context, workspace types.IDV7) (*plans.Plan, error) {
	w, err := i.workspaces.Get(ctx, workspace)
	if err != nil {
		return nil, fmt.Errorf("failed to load the workspace: %w", err)
	}
	planID := w.Plan()
	if !planID.Valid {
		return nil, nil //nolint:nilnil // no quota
	}
	q, err := i.plans.Get(ctx, planID.IDV7)
	if errors.Is(err, plans.ErrNoSuchPlan) {
		return nil, nil //nolint:nilnil // a deleted quota limits nothing
	}
	if err != nil {
		return nil, fmt.Errorf("failed to load the workspace quota: %w", err)
	}
	return q, nil
}

// messageCount returns the number of messages of a workspace, the sum of
// its chats' counters, cached for [MessageCountTTL].
func (i *Instance) messageCount(ctx context.Context, workspace types.IDV7) (int64, error) {
	now := time.Now()
	i.messageCountsMtx.Lock()
	cached, ok := i.messageCounts[workspace]
	i.messageCountsMtx.Unlock()
	if ok && now.Sub(cached.at) < MessageCountTTL {
		return cached.count, nil
	}
	count, err := i.db.Read().GetRepository().SumWorkspaceChatMessages(ctx, workspace)
	if err != nil {
		i.logger.Warn("failed to count workspace messages", zap.Error(err))
		return 0, db.Error(err)
	}
	i.messageCountsMtx.Lock()
	i.messageCounts[workspace] = messageCount{count: count, at: now}
	i.messageCountsMtx.Unlock()
	return count, nil
}

// countSent adds a message sent through this instance to the cached count,
// so the instance does not overshoot the quota by more than its peers do.
func (i *Instance) countSent(workspace types.IDV7) {
	i.messageCountsMtx.Lock()
	defer i.messageCountsMtx.Unlock()
	if cached, ok := i.messageCounts[workspace]; ok {
		cached.count++
		i.messageCounts[workspace] = cached
	}
}
