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
//
// A message the broker refuses is sent again later, up to maxRetries times,
// then marked fatal. A broker that is unavailable ([ErrUnavailable]) uses up
// no attempt: the messages wait, however long it lasts. Nothing is sent
// while the driver is disconnected; it finds out by itself when the broker is
// back, without needing a send.
func (b *Instance) ProcessOutbox(ctx context.Context, count uint32, maxRetries uint8) {
	if b.disconnected() {
		return
	}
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

	published, err = b.sendBatch(ctx, q, res, maxRetries)
	if err != nil {
		b.logger.Error("failed to update message in outbox", zap.Error(err))
	}
}

// Flush sends the given outbox messages right away, instead of waiting for
// the outbox processor. Call it after the transaction that published them
// committed (see [Instance.Publish]). Messages already sent, or being sent
// by the processor, are skipped; a message that fails to send stays in the
// outbox for the processor to retry, and all of them do while the broker is
// disconnected. Errors are logged, not returned: the processor is the
// fallback.
func (b *Instance) Flush(ctx context.Context, ids ...types.IDV7) {
	if len(ids) == 0 || b.disconnected() {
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
			if errors.Is(errPublish, ErrUnavailable) {
				break
			}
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

const (
	// outboxRetryDelay is the wait before sending again a message the broker
	// refused; it doubles with each attempt.
	outboxRetryDelay = 10 * time.Second
	// outboxMaxRetryDelay is the longest of these waits.
	outboxMaxRetryDelay = 10 * time.Minute
)

// disconnected tells whether the driver knows the broker cannot be reached.
func (b *Instance) disconnected() bool {
	return b.driver != nil && !b.driver.Connected()
}

// sendBatch sends messages of the outbox and records the outcome of each, and
// returns how many were sent. Its error is that of the database.
func (b *Instance) sendBatch(
	ctx context.Context,
	q repository.TXQuerier,
	batch []*repository.Outbox,
	maxRetries uint8,
) (int, error) {
	published := 0
	// The channels that cannot be sent to now: the rest of their messages
	// wait for the next run, without holding back the other channels.
	unavailable := map[string]bool{}
	for _, msg := range batch {
		if unavailable[msg.Channel] {
			continue
		}
		errPublish := b.doPublish(ctx, messages.EnvelopeFromDB(msg), b.logger)
		if errors.Is(errPublish, ErrUnavailable) {
			OutboxRetriesTotal.Inc(msg.Channel)
			if b.disconnected() {
				return published, nil
			}
			unavailable[msg.Channel] = true
			continue
		}
		if errPublish != nil {
			if err := b.refused(ctx, q, msg, errPublish, maxRetries); err != nil {
				return published, err
			}
			continue
		}
		published++
		OutboxSentTotal.Inc(msg.Channel, "processor")
		if err := q.UpdateOutboxPublished(ctx, msg.ID); err != nil {
			return published, err
		}
	}
	return published, nil
}

// refused records that a message was refused: it is sent again after a
// delay, or given up when it can never be sent or was refused too often.
func (b *Instance) refused(
	ctx context.Context,
	q repository.TXQuerier,
	msg *repository.Outbox,
	cause error,
	maxRetries uint8,
) error {
	reason := "max_retries"
	switch {
	case errors.Is(cause, ErrPermanent):
		reason = "permanent"
	case msg.Retries < maxRetries:
		OutboxRetriesTotal.Inc(msg.Channel)
		delay := min(outboxRetryDelay<<msg.Retries, outboxMaxRetryDelay)
		return q.UpdateOutboxRetry(ctx, &repository.UpdateOutboxRetryParams{
			ID:           msg.ID,
			DelaySeconds: delay.Seconds(),
		})
	}
	OutboxFailedTotal.Inc(msg.Channel, reason)
	b.logger.Error("giving up on outbox message",
		zap.Error(cause),
		zap.String("reason", reason),
		zap.String("message_id", msg.ID.String()),
		zap.String("message_type", msg.Type),
		zap.String("channel", msg.Channel),
	)
	return q.UpdateOutboxFatal(ctx, msg.ID)
}

func (b *Instance) startOutbox(runningCtx context.Context, cfg Config) {
	if b.outboxTicker != nil {
		b.outboxTicker.Stop()
	}
	b.outboxTicker = time.NewTicker(time.Duration(cfg.OutboxFrequency) * time.Second)
	wake := make(chan struct{}, 1)
	go b.listenOutbox(runningCtx, wake)
	reconnected := make(chan struct{}, 1)
	b.driver.OnReconnect(func() { signal(reconnected) })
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
			case <-reconnected:
				run("reconnect")
			case <-runningCtx.Done():
				return
			}
		}
	}()
	b.logger.Info("outbox started")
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
