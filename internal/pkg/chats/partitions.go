package chats

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
)

const (
	// PartitionsAhead is how many months of partitions exist ahead of the
	// current one.
	PartitionsAhead = 3
	// partitionsJob names the single-instance lock of the partitions job.
	partitionsJob = "chats.partitions"
	// partitionsPeriod is how often the job runs, after startup.
	partitionsPeriod = 24 * time.Hour
)

// defaultPartitions are the catch-all partitions, which should stay empty.
var defaultPartitions = []string{
	"chats_messages_default",
	"chats_messages_edits_default",
	"chats_messages_reactions_default",
	"chats_messages_files_default",
	"chats_events_default",
}

// MaintainPartitions creates the monthly partitions of the chat tables
// [PartitionsAhead] months ahead, drops the change log months older than
// the instance retention cap, and warns when a catch-all partition holds
// rows. It runs on one instance at a time; returns false when another
// instance was running it.
func (i *Instance) MaintainPartitions(ctx context.Context) (bool, error) {
	keep, err := i.settings.GetInt64(ctx, SettingsCategory, SettingsEventsRetentionMonthsCap)
	if err != nil {
		return false, fmt.Errorf("failed to read the change log retention: %w", err)
	}
	return db.RunExclusive(ctx, i.db, partitionsJob, func(ctx context.Context, tx pgx.Tx) error {
		return i.maintainPartitions(ctx, tx, keep)
	})
}

func (i *Instance) maintainPartitions(ctx context.Context, tx pgx.Tx, keepMonths int64) error {
	if _, err := tx.Exec(ctx, "SET LOCAL client_min_messages = warning"); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "SELECT chats_ensure_partitions($1)", PartitionsAhead); err != nil {
		return fmt.Errorf("failed to create chat partitions: %w", err)
	}
	var dropped int
	if err := tx.QueryRow(ctx, "SELECT chats_drop_partitions_before('chats_events', $1)", keepMonths).
		Scan(&dropped); err != nil {
		return fmt.Errorf("failed to drop old change log partitions: %w", err)
	}
	if dropped > 0 {
		i.logger.Info("dropped old chat change log partitions", zap.Int("count", dropped))
	}
	for _, table := range defaultPartitions {
		var rows bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM "+table+")").Scan(&rows); err != nil {
			return fmt.Errorf("failed to check %s: %w", table, err)
		}
		if rows {
			i.logger.Warn("a chat catch-all partition holds rows; their months have no partition",
				zap.String("table", table))
		}
	}
	return nil
}

func (i *Instance) runPartitionsJob() {
	run := func() {
		if _, err := i.MaintainPartitions(i.runningCtx); err != nil {
			i.logger.Warn("chat partitions job failed", zap.Error(err))
		}
		if n, err := i.SweepOrphanFiles(i.runningCtx); err != nil {
			i.logger.Warn("chat orphan files sweep failed", zap.Error(err))
		} else if n > 0 {
			i.logger.Info("deleted orphan chat files", zap.Int("count", n))
		}
	}
	run()
	t := time.NewTicker(partitionsPeriod)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			run()
		case <-i.runningCtx.Done():
			return
		}
	}
}
