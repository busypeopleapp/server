package broker

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// SaveToOutbox saves the message to the outbox for later processing.
func (b *Instance) SaveToOutbox(ctx context.Context, env *messages.Envelope, priority uint8, tx ...pgx.Tx) error {
	if err := env.Validate(); err != nil {
		return err
	}
	if !Channel(env.Channel).IsValid() {
		return ErrInvalidChannel
	}

	q := repository.QWithOptionalTX(b.db.Write().GetRepository(), tx...)
	if _, err := q.InsertOutbox(ctx, env.GetInsertOutboxParams(priority)); err != nil {
		return err
	}
	OutboxSavedTotal.Inc(env.Channel)
	// Delivered on commit: the processors wake as soon as it is visible.
	return q.NotifyOutbox(ctx)
}

// ProcessOutbox processes the outbox messages, sending them to the appropriate channels.
func (b *Instance) ProcessOutbox(ctx context.Context, count uint32, maxRetries uint8) {
	tx, errBegin := b.db.Write().GetConn().Begin(ctx)
	if errBegin != nil {
		b.logger.Error("failed to begin transaction for outbox processing", zap.Error(errBegin))
		return
	}
	var err error
	var got int
	var published int

	defer func() {
		if err != nil {
			if errRollback := tx.Rollback(ctx); errRollback != nil {
				b.logger.Error("failed to rollback transaction after outbox processing error", zap.Error(errRollback))
			}
			return
		}
		if errCommit := tx.Commit(ctx); errCommit != nil {
			b.logger.Error("failed to commit transaction after outbox processing", zap.Error(errCommit))
			return
		}
		if got > 0 {
			b.logger.Debug("outbox processed", zap.Int("messages_count", got), zap.Int("messages_published", published))
		}
	}()

	q := b.db.Write().GetRepository().WithTx(tx)
	res, err := q.SelectOutboxToSend(ctx, int32(count))
	if err != nil {
		b.logger.Error("failed to get outbox messages", zap.Error(err))
		return
	}
	got = len(res)

	if got == 0 {
		return
	}
	OutboxRunMessages.Observe(float64(got))

	for _, msg := range res {
		env := messages.EnvelopeFromDB(msg)
		errPublish := b.doPublish(ctx, env, b.logger)

		switch {
		case errors.Is(errPublish, ErrPermanent):
			OutboxFailedTotal.Inc(env.Channel, "permanent")
			err = q.UpdateOutboxFatal(ctx, env.ID)
		case errPublish != nil:
			if msg.Retries >= maxRetries {
				OutboxFailedTotal.Inc(env.Channel, "max_retries")
				err = q.UpdateOutboxFatal(ctx, env.ID)
				break
			}
			OutboxRetriesTotal.Inc(env.Channel)
			err = q.UpdateOutboxRetry(ctx, env.ID)
		default:
			published++
			OutboxSentTotal.Inc(env.Channel, "processor")
			err = q.UpdateOutboxPublished(ctx, env.ID)
		}
		if err != nil {
			b.logger.Error("failed to update message in outbox", zap.Error(err))
			return
		}
	}
}

// Flush sends the given outbox messages right away, instead of waiting for
// the outbox processor. Call it after the transaction that published them
// committed (see [Instance.Publish]). Messages already sent, or being sent
// by the processor, are skipped; a message that fails to send stays in the
// outbox for the processor to retry. Errors are logged, not returned: the
// processor is the fallback.
func (b *Instance) Flush(ctx context.Context, ids ...types.IDV7) {
	if len(ids) == 0 {
		return
	}
	tx, err := b.db.Write().GetConn().Begin(ctx)
	if err != nil {
		b.logger.Warn("failed to begin transaction for outbox flush", zap.Error(err))
		return
	}
	defer db.RollbackIfNeeded(ctx, &tx, b.logger)

	q := b.db.Write().GetRepository().WithTx(tx)
	rows, err := q.SelectOutboxByIDsToSend(ctx, ids)
	if err != nil {
		b.logger.Warn("failed to get outbox messages to flush", zap.Error(err))
		return
	}
	for _, row := range rows {
		env := messages.EnvelopeFromDB(row)
		if errPublish := b.doPublish(ctx, env, b.logger); errPublish != nil {
			b.logger.Warn("failed to flush outbox message, leaving it to the processor",
				zap.Error(errPublish), zap.String("message_id", env.ID.String()))
			continue
		}
		OutboxSentTotal.Inc(env.Channel, "flush")
		if err = q.UpdateOutboxPublished(ctx, env.ID); err != nil {
			b.logger.Warn("failed to mark flushed outbox message as published", zap.Error(err))
			return
		}
	}
	if err = db.CommitIfOwned(ctx, &tx); err != nil {
		b.logger.Warn("failed to commit outbox flush", zap.Error(err))
	}
}

func (b *Instance) startOutbox(runningCtx context.Context, cfg Config) error {
	if b.outboxTicker != nil {
		b.outboxTicker.Stop()
	}
	b.outboxTicker = time.NewTicker(time.Duration(cfg.OutboxFrequency) * time.Second)
	wake := make(chan struct{}, 1)
	go b.listenOutbox(runningCtx, wake)
	run := func(trigger string) {
		start := time.Now()
		OutboxRunsTotal.Inc(trigger)
		b.ProcessOutbox(runningCtx, cfg.OutboxCount, cfg.OutboxMaxRetry)
		OutboxRunDurationSeconds.Since(start)
	}
	OutboxPending.Use(func() float64 { return float64(b.readBacklog().Pending) })
	OutboxOldestPendingSeconds.Use(func() float64 { return b.readBacklog().OldestSeconds })
	go func() {
		for {
			select {
			case <-b.outboxTicker.C:
				run("ticker")
			case <-wake:
				run("notify")
			case <-runningCtx.Done():
				return
			}
		}
	}()
	b.logger.Info("outbox started")
	return nil
}

// outboxChannel is the Postgres notification channel of new outbox
// messages.
const outboxChannel = "broker_outbox"

// listenRetry is how long the outbox listener waits before reconnecting.
const listenRetry = 5 * time.Second

// poolAcquirer is a connection pool a dedicated connection can be taken
// from; the database driver's pool is one.
type poolAcquirer interface {
	Acquire(ctx context.Context) (*pgxpool.Conn, error)
}

// listenOutbox listens to the outbox notifications on a dedicated
// connection and wakes the processor (`wake`, never blocking: wakes
// coalesce). Without a pool to take a connection from (tests), the
// processor's ticker alone sends the messages.
func (b *Instance) listenOutbox(ctx context.Context, wake chan<- struct{}) {
	pool, ok := b.db.Write().GetConn().(poolAcquirer)
	if !ok {
		return
	}
	for ctx.Err() == nil {
		if err := b.listenOnce(ctx, pool, wake); err != nil && ctx.Err() == nil {
			b.logger.Warn("outbox listener failed, retrying", zap.Error(err))
			select {
			case <-time.After(listenRetry):
			case <-ctx.Done():
			}
		}
	}
}

// listenOnce listens on one connection until it fails or the instance
// stops. The connection is closed afterwards rather than returned to the
// pool, where it would keep listening.
func (b *Instance) listenOnce(ctx context.Context, pool poolAcquirer, wake chan<- struct{}) error {
	pooled, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("failed to acquire a connection: %w", err)
	}
	conn := pooled.Hijack()
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), listenRetry)
		defer cancel()
		_ = conn.Close(closeCtx)
	}()
	if _, err = conn.Exec(ctx, "LISTEN "+outboxChannel); err != nil {
		return fmt.Errorf("failed to listen: %w", err)
	}
	// Messages written while not listening.
	signal(wake)
	for {
		if _, err = conn.WaitForNotification(ctx); err != nil {
			return fmt.Errorf("failed to wait for notifications: %w", err)
		}
		signal(wake)
	}
}

// signal wakes the processor unless a wake is already pending.
func signal(wake chan<- struct{}) {
	select {
	case wake <- struct{}{}:
	default:
	}
}

// backlogTTL is how long a read backlog serves the metrics: both backlog
// gauges, read in the same scrape, share one query.
const backlogTTL = time.Second

// outboxBacklog is the last read backlog of the outbox.
type outboxBacklog struct {
	mu   sync.Mutex
	at   time.Time
	last repository.SelectOutboxBacklogRow
}

// readBacklog is the outbox's backlog, read at most once a [backlogTTL];
// the last one read when it cannot be.
func (b *Instance) readBacklog() repository.SelectOutboxBacklogRow {
	b.backlog.mu.Lock()
	defer b.backlog.mu.Unlock()
	if time.Since(b.backlog.at) < backlogTTL {
		return b.backlog.last
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	row, err := b.db.Read().GetRepository().SelectOutboxBacklog(ctx)
	if err != nil {
		b.logger.Warn("failed to read the outbox backlog", zap.Error(err))
		return b.backlog.last
	}
	b.backlog.at, b.backlog.last = time.Now(), *row
	return b.backlog.last
}
