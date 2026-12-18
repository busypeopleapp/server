package integrations

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ErrWebhooksNotPaused is returned when resuming the webhooks of an
// integration that are not paused.
var ErrWebhooksNotPaused = errors.New("webhooks not paused")

// The webhook delivery schedule.
const (
	// RetryWindow is how long a delivery is tried again: past it, a
	// failed one is dropped (expired).
	RetryWindow = 24 * time.Hour
	// PauseAfter is how long a webhook fails before it is paused.
	PauseAfter = 24 * time.Hour
	// ProbeInterval is how often a paused webhook is probed with its
	// oldest delivery waiting: an answer resumes it.
	ProbeInterval = 15 * time.Minute
	// retryBase is the delay after a first failure; it doubles with each
	// one, up to retryMax, give or take retryJitter.
	retryBase   = 30 * time.Second
	retryMax    = time.Hour
	retryJitter = 0.2
	// postponeDelay is how long a delivery waits while integrations are
	// off or the integration is not set up, without counting an attempt.
	postponeDelay = 5 * time.Minute
	// deliveryPoll is how often the worker looks for deliveries due.
	deliveryPoll = time.Second
	// deliveryConcurrency is how many webhooks a server sends at once.
	deliveryConcurrency = 16
	// deliveryPerIntegration is how many an integration gets at once, so
	// a slow one does not hold the others up.
	deliveryPerIntegration = 2
	// deliveryScan is how many deliveries due a claim looks at.
	deliveryScan = 200
	// deliveryLease is how long a claimed delivery is held: past it,
	// another worker may take it (this server stopped).
	deliveryLease = WebhookTimeout + time.Minute
	// probeBatch is the most webhooks probed at once.
	probeBatch = 16
	// maxErrorLength bounds the error kept for an attempt.
	maxErrorLength = 500
	// cleanBatch is the most expired events deleted at each worker run.
	cleanBatch = 10000
)

// The webhook states shown to the admins.
const (
	WebhookActive = "active"
	WebhookPaused = "paused"
)

// The delivery states.
const (
	DeliveryPending   = "pending"
	DeliveryDelivered = "delivered"
	DeliveryDropped   = "dropped"
)

// The reasons a delivery is dropped.
const (
	dropBacklog   = "backlog"
	dropExpired   = "expired"
	dropRemoved   = "removed"
	dropNoWebhook = "no_webhook"
)

// The outcomes of an attempt, for the metrics.
const (
	outcomeDelivered = "delivered"
	outcomeFailed    = "failed"
	outcomeDropped   = "dropped"
)

// Delivery is the webhook delivery of an event, in the delivery log.
type Delivery struct {
	Event types.IDV7
	Type  Event
	// State is pending, delivered or dropped.
	State    string
	Attempts int32
	// NextAttemptAt is when a pending one is tried again.
	NextAttemptAt *time.Time
	LastAttemptAt *time.Time
	// LastStatus is the HTTP status of the last answer; nil without one.
	LastStatus *int32
	// LastError is why the last attempt failed.
	LastError *string
	// DroppedReason is why it was given up: backlog, expired, removed or
	// no_webhook.
	DroppedReason *string
	DeliveredAt   *time.Time
	CreatedAt     time.Time
}

// WebhookHealth is how an integration's webhook fares.
type WebhookHealth struct {
	// State is active or paused.
	State string
	// FailingSince is when its failures began; nil while it answers.
	FailingSince *time.Time
	// PausedAt is when it was paused; nil while active.
	PausedAt *time.Time
	// Pending is how many deliveries wait.
	Pending int64
	// Dropped is how many were dropped past its backlog (within the
	// events' retention).
	Dropped int64
}

// Deliveries gives an integration's delivery log, newest first, and
// how many there are.
func (i *Instance) Deliveries(
	ctx context.Context,
	workspace, id types.IDV7,
	limit, offset int32,
) ([]Delivery, int64, error) {
	if _, err := i.Get(ctx, workspace, id); err != nil {
		return nil, 0, err
	}
	rows, err := i.db.Read().GetRepository().SelectIntegrationDeliveries(ctx,
		&repository.SelectIntegrationDeliveriesParams{Integration: id, Max: limit, Skip: offset})
	if err != nil {
		return nil, 0, db.Error(err)
	}
	out := make([]Delivery, 0, len(rows))
	var total int64
	for _, r := range rows {
		total = r.FullCount
		d := Delivery{
			Event:         r.Event,
			Type:          Event(r.EventType),
			State:         r.State,
			Attempts:      r.Attempts,
			LastAttemptAt: db.ToTimePTR(r.LastAttemptAt),
			LastStatus:    db.ToInt4PTR(r.LastStatus),
			LastError:     db.ToStringPTR(r.LastError),
			DroppedReason: db.ToStringPTR(r.DroppedReason),
			DeliveredAt:   db.ToTimePTR(r.DeliveredAt),
			CreatedAt:     r.CreatedAt,
		}
		if r.State == DeliveryPending {
			d.NextAttemptAt = new(r.NextAttemptAt)
		}
		out = append(out, d)
	}
	return out, total, nil
}

// Webhooks gives the webhook health of integrations, by integration.
func (i *Instance) Webhooks(ctx context.Context, ids []types.IDV7) (map[types.IDV7]WebhookHealth, error) {
	out := make(map[types.IDV7]WebhookHealth, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := i.db.Read().GetRepository().SelectIntegrationWebhooks(ctx, ids)
	if err != nil {
		return nil, db.Error(err)
	}
	for _, r := range rows {
		h := WebhookHealth{
			State:        WebhookActive,
			FailingSince: db.ToTimePTR(r.FailingSince),
			PausedAt:     db.ToTimePTR(r.PausedAt),
			Pending:      r.Pending,
			Dropped:      r.Dropped,
		}
		if h.PausedAt != nil {
			h.State = WebhookPaused
		}
		out[r.Integration] = h
	}
	return out, nil
}

// ResumeWebhooks resumes an integration's paused webhook: its deliveries
// waiting are sent again right away. [ErrWebhooksNotPaused] when it is
// not paused.
func (i *Instance) ResumeWebhooks(ctx context.Context, workspace, id, admin types.IDV7) (Integration, error) {
	var out Integration
	err := i.inTx(ctx, func(tx pgx.Tx) error {
		in, err := i.lockForUpdate(ctx, tx, workspace, id)
		if err != nil {
			return err
		}
		q := i.db.Write().GetRepository().WithTx(tx)
		w, err := q.ClearIntegrationWebhook(ctx, id)
		if db.IsErrNotFound(err) || err == nil && !w.PausedAt.Valid {
			return ErrWebhooksNotPaused
		}
		if err != nil {
			return db.Error(err)
		}
		if _, err = q.RescheduleIntegrationDeliveries(ctx, id); err != nil {
			return db.Error(err)
		}
		if err = i.log(ctx, tx, repository.AdminLogActionUpdate, in, &admin,
			map[string]string{"webhooks": "resumed"}); err != nil {
			return err
		}
		out = in
		return i.changed(ctx, tx, in, false)
	})
	if err != nil {
		return Integration{}, err
	}
	WebhooksResumedTotal.Inc("admin")
	i.wake()
	return out, nil
}

// DeliverOnce runs the delivery worker once and waits for it: it probes
// the paused webhooks due, then claims the deliveries due (as many as
// there are free slots) and sends them. It answers how many it sent.
func (i *Instance) DeliverOnce(ctx context.Context) int {
	var wg sync.WaitGroup
	n := i.deliverRound(ctx, &wg)
	wg.Wait()
	return n
}

// RetryDelay is how long a delivery waits after its nth failed attempt:
// 30 s doubling with each one up to an hour, give or take 20%.
func RetryDelay(attempt int) time.Duration {
	d := retryBase
	for n := 1; n < attempt && d < retryMax; n++ {
		d *= 2
	}
	d = min(d, retryMax)
	jitter := 1 + retryJitter*(2*rand.Float64()-1) //nolint:gosec // jitter, not a secret
	return time.Duration(float64(d) * jitter)
}

// deliverRound starts the sends of a round; wg follows them.
func (i *Instance) deliverRound(ctx context.Context, wg *sync.WaitGroup) int {
	started := i.probe(ctx, wg)
	free := deliveryConcurrency - i.inFlight()
	if free <= 0 {
		return started
	}
	rows, err := i.db.Write().GetRepository().ClaimIntegrationDeliveries(ctx,
		&repository.ClaimIntegrationDeliveriesParams{
			LeaseUntil:     time.Now().Add(deliveryLease),
			Busy:           i.busy(),
			Scan:           deliveryScan,
			PerIntegration: deliveryPerIntegration,
			Max:            int32(free),
		})
	if err != nil {
		if ctx.Err() == nil {
			i.logger.Warn("failed to claim webhook deliveries", zap.Error(err))
		}
		return started
	}
	for _, r := range rows {
		i.startSend(ctx, wg, claimed{
			event: r.Event, integration: r.Integration, attempts: r.Attempts, createdAt: r.CreatedAt,
			eventType: Event(r.EventType), payload: r.Payload,
		})
	}
	return started + len(rows)
}

// claimed is a delivery claimed by the worker.
type claimed struct {
	event       types.IDV7
	integration types.IDV7
	attempts    int32
	createdAt   time.Time
	eventType   Event
	payload     []byte
}

// probe sends the oldest delivery waiting of each paused webhook due a
// probe; an answer resumes it.
func (i *Instance) probe(ctx context.Context, wg *sync.WaitGroup) int {
	q := i.db.Write().GetRepository()
	ids, err := q.ClaimIntegrationProbes(ctx, &repository.ClaimIntegrationProbesParams{
		Next: time.Now().Add(ProbeInterval), Max: probeBatch,
	})
	if err != nil {
		if ctx.Err() == nil {
			i.logger.Warn("failed to claim webhook probes", zap.Error(err))
		}
		return 0
	}
	n := 0
	for _, id := range ids {
		row, perr := q.SelectOldestPendingDelivery(ctx, id)
		if db.IsErrNotFound(perr) {
			continue
		}
		if perr != nil {
			i.logger.Warn("failed to read a delivery to probe a webhook with", zap.Error(perr))
			continue
		}
		i.startSend(ctx, wg, claimed{
			event: row.Event, integration: row.Integration, attempts: row.Attempts, createdAt: row.CreatedAt,
			eventType: Event(row.EventType), payload: row.Payload,
		})
		n++
	}
	return n
}

// startSend sends a delivery in its own goroutine.
func (i *Instance) startSend(ctx context.Context, wg *sync.WaitGroup, c claimed) {
	i.flightMu.Lock()
	i.flight[c.integration]++
	i.flightMu.Unlock()
	wg.Go(func() {
		defer func() {
			i.flightMu.Lock()
			if i.flight[c.integration]--; i.flight[c.integration] <= 0 {
				delete(i.flight, c.integration)
			}
			i.flightMu.Unlock()
		}()
		if err := i.send(ctx, c); err != nil && ctx.Err() == nil {
			i.logger.Warn("failed to deliver a webhook", zap.String("integration", c.integration.String()),
				zap.String("event", c.event.String()), zap.Error(err))
		}
	})
}

// send makes an attempt at a delivery and records its outcome.
func (i *Instance) send(ctx context.Context, c claimed) error {
	q := i.db.Write().GetRepository()
	row, err := q.SelectIntegrationByID(ctx, c.integration)
	if err != nil {
		return db.Error(err)
	}
	in, err := fromRow(row)
	if err != nil {
		return err
	}
	removed := in.RemovedAt != nil
	switch {
	case removed && c.eventType != EventInstallationDeleted:
		return i.drop(ctx, c, dropRemoved, false, nil, nil)
	case in.Manifest.WebhookURL == "":
		return i.drop(ctx, c, dropNoWebhook, false, nil, nil)
	case !removed:
		if wait, werr := i.mustWait(ctx, in); werr != nil || wait {
			if werr == nil {
				werr = i.postpone(ctx, c)
			}
			return werr
		}
	}
	reach, err := i.webhookReach(ctx)
	if err != nil {
		return err
	}
	now := time.Now()
	header := webhookHeader(c, in.ID, now.Unix(), SignWebhook(i.SigningSecret(in), now.Unix(), c.payload))
	sendCtx, cancel := context.WithTimeout(ctx, WebhookTimeout)
	status, serr := i.sender.Send(sendCtx, in.Manifest.WebhookURL, header, c.payload, reach)
	cancel()
	if serr == nil && status >= 200 && status < 300 {
		DeliveriesDurationSeconds.Since(now, outcomeDelivered)
		return i.delivered(ctx, c, in, status)
	}
	if ctx.Err() != nil {
		return ctx.Err() // stopping: the lease brings it back
	}
	DeliveriesDurationSeconds.Since(now, outcomeFailed)
	return i.failed(ctx, c, in, status, serr)
}

// webhookHeader is the header of a webhook delivery. Header names are
// case-insensitive: they are documented as X-BusyPeople-*, and sent in
// Go's canonical form (X-Busypeople-*).
//
//nolint:canonicalheader // the documented names
func webhookHeader(c claimed, installation types.IDV7, timestamp int64, signature string) http.Header {
	header := http.Header{}
	header.Set("Content-Type", "application/json")
	header.Set("User-Agent", webhookUserAgent)
	header.Set(HeaderEvent, string(c.eventType))
	header.Set(HeaderEventID, c.event.String())
	header.Set(HeaderInstallation, installation.String())
	header.Set(HeaderTimestamp, strconv.FormatInt(timestamp, 10))
	header.Set(HeaderSignature, signature)
	return header
}

// mustWait tells whether a delivery waits without an attempt: while
// integrations are off in the workspace, or the integration is not set
// up (its secret was rotated).
func (i *Instance) mustWait(ctx context.Context, in Integration) (bool, error) {
	if !in.SetUp {
		return true, nil
	}
	err := i.Availability(ctx, in.Workspace)
	if errors.Is(err, ErrUnavailable) {
		return true, nil
	}
	return false, err
}

// postpone moves a delivery's next attempt, or drops it once its retry
// window is over.
func (i *Instance) postpone(ctx context.Context, c claimed) error {
	if time.Since(c.createdAt) >= RetryWindow {
		return i.drop(ctx, c, dropExpired, false, nil, nil)
	}
	if err := i.db.Write().GetRepository().PostponeIntegrationDelivery(ctx,
		&repository.PostponeIntegrationDeliveryParams{Event: c.event, NextAttemptAt: time.Now().Add(postponeDelay)},
	); err != nil {
		return db.Error(err)
	}
	return nil
}

// delivered records a delivery answered: the webhook is healthy again,
// and resumed if it was paused (a probe).
func (i *Instance) delivered(ctx context.Context, c claimed, in Integration, status int) error {
	DeliveriesTotal.Inc(outcomeDelivered, string(c.eventType))
	return i.inTx(ctx, func(tx pgx.Tx) error {
		q := i.db.Write().GetRepository().WithTx(tx)
		if err := q.SetIntegrationDeliveryDone(ctx, &repository.SetIntegrationDeliveryDoneParams{
			Event: c.event, Status: int32(status),
		}); err != nil {
			return db.Error(err)
		}
		w, err := q.ClearIntegrationWebhook(ctx, in.ID)
		if db.IsErrNotFound(err) || err == nil && !w.PausedAt.Valid {
			return nil
		}
		if err != nil {
			return db.Error(err)
		}
		// A probe got an answer: the webhook resumes.
		if _, err = q.RescheduleIntegrationDeliveries(ctx, in.ID); err != nil {
			return db.Error(err)
		}
		WebhooksResumedTotal.Inc("probe")
		i.wake()
		if in.RemovedAt != nil {
			return nil
		}
		return i.changed(ctx, tx, in, false)
	})
}

// failed records a failed attempt: retried later with a growing delay,
// or dropped past the retry window (or at once for a removed
// integration's last event). The webhook pauses after failing for
// [PauseAfter], and its admins are told.
func (i *Instance) failed(ctx context.Context, c claimed, in Integration, status int, cause error) error {
	var statusArg *int32
	if status > 0 {
		statusArg = new(int32(status))
	}
	message := "answered " + strconv.Itoa(status)
	if cause != nil {
		message = cause.Error()
	}
	if len(message) > maxErrorLength {
		message = message[:maxErrorLength]
	}
	if in.RemovedAt != nil {
		return i.drop(ctx, c, dropRemoved, true, statusArg, &message)
	}
	if time.Since(c.createdAt) >= RetryWindow {
		if err := i.drop(ctx, c, dropExpired, true, statusArg, &message); err != nil {
			return err
		}
	} else {
		DeliveriesTotal.Inc(outcomeFailed, string(c.eventType))
		if err := i.db.Write().GetRepository().SetIntegrationDeliveryFailed(ctx,
			&repository.SetIntegrationDeliveryFailedParams{
				Event:         c.event,
				Status:        db.FromInt4PTR(statusArg),
				Error:         db.FromString(message),
				NextAttemptAt: time.Now().Add(RetryDelay(int(c.attempts) + 1)),
			}); err != nil {
			return db.Error(err)
		}
	}
	return i.webhookFailed(ctx, in)
}

// webhookFailed records that an integration's webhook failed, and
// pauses it once it has failed for [PauseAfter].
func (i *Instance) webhookFailed(ctx context.Context, in Integration) error {
	return i.inTx(ctx, func(tx pgx.Tx) error {
		q := i.db.Write().GetRepository().WithTx(tx)
		if _, err := q.SetIntegrationWebhookFailing(ctx, in.ID); err != nil {
			return db.Error(err)
		}
		_, err := q.PauseIntegrationWebhook(ctx, &repository.PauseIntegrationWebhookParams{
			Integration: in.ID, Before: time.Now().Add(-PauseAfter), ProbeAt: time.Now().Add(ProbeInterval),
		})
		if db.IsErrNotFound(err) {
			return nil
		}
		if err != nil {
			return db.Error(err)
		}
		WebhooksPausedTotal.Inc()
		i.logger.Info("paused an integration's webhook after a day of failures",
			zap.String("integration", in.ID.String()))
		if err = i.notifyAdmins(ctx, tx, in, NotificationWebhooksPaused); err != nil {
			return err
		}
		return i.changed(ctx, tx, in, false)
	})
}

// drop gives a delivery up, after an attempt when attempted.
func (i *Instance) drop(
	ctx context.Context,
	c claimed,
	reason string,
	attempted bool,
	status *int32,
	message *string,
) error {
	if attempted {
		DeliveriesTotal.Inc(outcomeDropped, string(c.eventType))
	}
	DeliveriesDroppedTotal.Inc(reason)
	if err := i.db.Write().GetRepository().DropIntegrationDelivery(ctx, &repository.DropIntegrationDeliveryParams{
		Event:     c.event,
		Reason:    reason,
		Attempted: attempted,
		Status:    db.FromInt4PTR(status),
		Error:     db.FromStringPTR(message),
	}); err != nil {
		return db.Error(err)
	}
	return nil
}

// runDeliveries runs the delivery worker until the module stops: a round
// on each tick, or when events were stored.
func (i *Instance) runDeliveries() {
	defer close(i.deliveriesDone)
	ticker := time.NewTicker(deliveryPoll)
	defer ticker.Stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		select {
		case <-i.runningCtx.Done():
			return
		case <-ticker.C:
		case <-i.wakeUp:
		}
		i.deliverRound(i.runningCtx, &wg)
	}
}

// wake asks the delivery worker for a round, without waiting.
func (i *Instance) wake() {
	select {
	case i.wakeUp <- struct{}{}:
	default:
	}
}

// inFlight is how many sends run.
func (i *Instance) inFlight() int {
	i.flightMu.Lock()
	defer i.flightMu.Unlock()
	n := 0
	for _, c := range i.flight {
		n += c
	}
	return n
}

// busy lists the integrations with sends running.
func (i *Instance) busy() []types.IDV7 {
	i.flightMu.Lock()
	defer i.flightMu.Unlock()
	out := make([]types.IDV7, 0, len(i.flight))
	for id := range i.flight {
		out = append(out, id)
	}
	return out
}

// cleanEvents deletes the events past their retention, with their
// deliveries.
func (i *Instance) cleanEvents(ctx context.Context) {
	n, err := i.db.Write().GetRepository().DeleteExpiredIntegrationEvents(ctx,
		&repository.DeleteExpiredIntegrationEventsParams{Before: time.Now().Add(-EventRetention), Max: cleanBatch})
	if err != nil {
		i.logger.Warn("failed to delete expired integration events", zap.Error(err))
		return
	}
	if n > 0 {
		i.logger.Debug("deleted expired integration events", zap.Int64("count", n))
	}
}
