package realtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// Integration sockets limits.
const (
	// MaxIntegrationSockets is how many sockets an integration may hold
	// open at once, across instances: one more is closed at once with
	// 4429.
	MaxIntegrationSockets = 5
	// IntegrationSlotTTL is how long an integration's socket counts
	// against [MaxIntegrationSockets] without a pong: a socket its server
	// lost stops counting after it.
	IntegrationSlotTTL = PongWait + PingPeriod
	// IntegrationEventsPage is how many events an integration's socket
	// reads at once.
	IntegrationEventsPage = 100
)

// Close codes of the integrations' sockets, beyond those of the members'.
const (
	// closeTooManySockets closes a socket past [MaxIntegrationSockets].
	closeTooManySockets = 4429
	// closeInternalError closes a socket whose catch-up failed.
	closeInternalError = websocket.CloseInternalServerErr
)

// Close reasons of the integrations' sockets, which the metrics tell
// apart.
const (
	reasonIntegrationRevoked = "integration removed or its secret changed"
	reasonIntegrationsOff    = "integrations are off"
	reasonCatchUpFailed      = "catch-up failed"
)

// How an integration event was sent, for the metrics.
const (
	viaReplay = "replay"
	viaLive   = "live"
)

// Errors an [IntegrationChecker] answers.
var (
	// ErrIntegrationRevoked tells an integration was removed, or must run
	// its setup again (its secret changed): its sockets close with 4401.
	ErrIntegrationRevoked = errors.New("integration revoked")
	// ErrIntegrationsOff tells integrations are off for the integration's
	// workspace (instance, plan or workspace switch): its sockets close
	// with 4403.
	ErrIntegrationsOff = errors.New("integrations are off")
)

// IntegrationChecker tells whether an integration's socket may stay open:
// nil while the integration is in place, set up with the secret of
// `generation`, and integrations are on for its workspace. It answers
// [ErrIntegrationRevoked] or [ErrIntegrationsOff] (wrapped) otherwise;
// any other error keeps the socket open until the next check.
type IntegrationChecker func(ctx context.Context, workspace, integration types.IDV7, generation int32) error

// integrationConn is what an integration's socket holds beyond a
// member's: its integration, and where it is in the integration's events.
type integrationConn struct {
	ticket IntegrationTicket
	// slot is the socket's member in the integration's Redis set of
	// sockets.
	slot string
	// lastEventID is where the socket asked to catch up from; nil for
	// live events only.
	lastEventID *types.IDV7
	// cursor is the last event sent; only the socket's pump reads and
	// writes it.
	cursor types.IDV7
	// wake asks the pump to send the events stored since the cursor;
	// check asks it to check the integration first.
	wake  chan struct{}
	check chan struct{}
	// finalCode and finalReason are the close the write loop applies when
	// it reaches the nil frame the pump queues after the last events.
	finalCode   int
	finalReason string
}

// integrationGapData is the data of an integration.gap frame.
type integrationGapData struct {
	LastEventID types.IDV7 `json:"last_event_id"`
}

// integrationReadyData is the data of an integration.ready frame.
type integrationReadyData struct {
	// LastEventID is the last event sent; null before the first one.
	LastEventID *types.IDV7 `json:"last_event_id"`
	// Replayed is how many events the catch-up sent.
	Replayed int `json:"replayed"`
}

// SetIntegrationChecker sets what tells whether an integration's socket
// may stay open (integrations sets it); without one, integration sockets
// close at their first check.
func (i *Instance) SetIntegrationChecker(f IntegrationChecker) {
	i.integrationCheckMtx.Lock()
	defer i.integrationCheckMtx.Unlock()
	i.integrationCheck = f
}

// ServeIntegration takes over an upgraded socket for an integration. The
// socket receives the integration's events only, as integration.event
// frames: from `lastEventID` on when given (an integration.gap frame when
// it is no longer stored), then live, without gap or duplicate. It is
// refused (closed with 4429) past [MaxIntegrationSockets]. It closes when
// the integration is removed or its secret changes (4401), or
// integrations go off for its workspace (4403), once the events stored
// before are sent.
func (i *Instance) ServeIntegration(
	ctx context.Context,
	conn *websocket.Conn,
	t IntegrationTicket,
	lastEventID *types.IDV7,
) error {
	if i.disabled {
		return ErrDisabled
	}
	slot := types.NewIDV7Random().String()
	ok, err := i.takeIntegrationSlot(ctx, t.Integration, slot)
	if err != nil {
		return err
	}
	if !ok {
		IntegrationsSocketsRefusedTotal.Inc()
		_ = conn.WriteControl(websocket.CloseMessage,
			websocket.FormatCloseMessage(closeTooManySockets, "too many sockets for this integration"),
			time.Now().Add(WriteWait))
		_ = conn.Close()
		return nil
	}

	c := newClient(conn, t.Bot, types.IDV7{}, []types.IDV7{t.Workspace})
	c.integration = &integrationConn{
		ticket:      t,
		slot:        slot,
		lastEventID: lastEventID,
		wake:        make(chan struct{}, 1),
		check:       make(chan struct{}, 1),
	}
	if err = i.register(ctx, c); err != nil {
		i.unregister(c)
		return err
	}

	SocketsOpen.Inc()
	SocketsOpenedTotal.Inc()
	IntegrationsSocketsOpen.Inc()
	go i.writeLoop(c)
	go i.readLoop(c)
	go i.pumpIntegration(c)
	return nil
}

// signal asks a pump for something without waiting: a request already
// waiting covers this one.
func signal(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

// integrationClients returns the local sockets of an integration.
func (i *Instance) integrationClients(integration types.IDV7) []*client {
	i.clientsMtx.RLock()
	defer i.clientsMtx.RUnlock()
	return collect(i.byIntegration[integration])
}

// handleIntegrationEvent wakes the local sockets of an integration an
// event was stored for: each reads the events after the last it sent.
func (i *Instance) handleIntegrationEvent(_ context.Context, _ pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.IntegrationEventStored](env)
	if err != nil {
		return err
	}
	for _, c := range i.integrationClients(msg.IntegrationID) {
		signal(c.integration.wake)
	}
	return nil
}

// checkIntegrationSockets asks the local sockets of an integration that
// changed to check it: removed, or its secret changed, they close.
func (i *Instance) checkIntegrationSockets(integration types.IDV7) {
	for _, c := range i.integrationClients(integration) {
		signal(c.integration.check)
	}
}

// pumpIntegration sends an integration's socket its events: the catch-up
// first, then the events stored since the last one sent each time it is
// woken. It runs until the socket closes. The events always come from the
// database, after the last one sent, in id order: the broker messages
// only wake it, so a catch-up running when a live event comes neither
// skips nor repeats one.
func (i *Instance) pumpIntegration(c *client) {
	ic := c.integration
	ctx := i.runningCtx
	if !i.catchUpIntegration(ctx, c) {
		return
	}
	for {
		select {
		case <-c.done:
			return
		case <-ic.wake:
			if _, open := i.sendIntegrationEvents(ctx, c, viaLive); !open {
				return
			}
		case <-ic.check:
			if !i.checkIntegration(ctx, c) {
				return
			}
		}
	}
}

// catchUpIntegration sets where the socket starts: after `lastEventID` when it is
// still stored (sending the events since), else after the last event
// stored (with an integration.gap frame when `lastEventID` was given).
// It ends with an integration.ready frame. False when the socket closed.
func (i *Instance) catchUpIntegration(ctx context.Context, c *client) bool {
	ic := c.integration
	replayed, fromLast := 0, true
	if ic.lastEventID != nil {
		var open bool
		replayed, fromLast, open = i.replay(ctx, c)
		if !open {
			return false
		}
	}
	if fromLast {
		last, err := i.db.Write().GetRepository().SelectLastIntegrationEventID(ctx, ic.ticket.Integration)
		if err != nil {
			return i.catchUpFailed(c, err)
		}
		if len(last) > 0 {
			ic.cursor = last[0]
		}
	}
	ready := integrationReadyData{Replayed: replayed}
	if !ic.cursor.Zero() {
		ready.LastEventID = new(ic.cursor)
	}
	return i.sendIntegrationFrame(c, FrameIntegrationReady, ready)
}

// replay sends the events after `lastEventID` when it is still stored,
// answering how many; else an integration.gap frame, and true to start
// after the last event stored. The last value is false when the socket
// closed.
func (i *Instance) replay(ctx context.Context, c *client) (int, bool, bool) {
	ic := c.integration
	ok, err := i.db.Write().GetRepository().IntegrationEventExists(ctx, &repository.IntegrationEventExistsParams{
		Integration: ic.ticket.Integration, ID: *ic.lastEventID,
	})
	if err != nil {
		return 0, false, i.catchUpFailed(c, err)
	}
	if !ok {
		IntegrationsCatchupsTotal.Inc("gap")
		return 0, true, i.sendIntegrationFrame(c, FrameIntegrationGap,
			integrationGapData{LastEventID: *ic.lastEventID})
	}
	IntegrationsCatchupsTotal.Inc("replayed")
	ic.cursor = *ic.lastEventID
	replayed, open := i.sendIntegrationEvents(ctx, c, viaReplay)
	return replayed, false, open
}

// catchUpFailed closes a socket whose catch-up could not be read.
func (i *Instance) catchUpFailed(c *client, err error) bool {
	i.logger.Warn("failed to catch an integration's socket up",
		zap.String("integration", c.integration.ticket.Integration.String()), zap.Error(err))
	c.close(closeInternalError, reasonCatchUpFailed)
	return false
}

// sendIntegrationEvents sends the events stored after the socket's
// cursor, a page at a time, waiting for room in its queue (events are
// never dropped: a socket too slow to take them is closed by its write
// deadline). A failed read is logged and tried again at the next wake or
// check. It answers how many it sent, and false when the socket closed.
func (i *Instance) sendIntegrationEvents(ctx context.Context, c *client, via string) (int, bool) {
	ic := c.integration
	ws := ic.ticket.Workspace
	q := i.db.Write().GetRepository()
	sent := 0
	for {
		rows, err := q.SelectIntegrationEventsAfter(ctx, &repository.SelectIntegrationEventsAfterParams{
			Integration: ic.ticket.Integration, After: ic.cursor, Max: IntegrationEventsPage,
		})
		if err != nil {
			i.logger.Warn("failed to read an integration's events",
				zap.String("integration", ic.ticket.Integration.String()), zap.Error(err))
			return sent, true
		}
		for _, r := range rows {
			if bytes.Compare(r.ID.ID[:], ic.cursor.ID[:]) <= 0 {
				continue
			}
			payload, errEncode := json.Marshal(Frame{Type: FrameIntegrationEvent, Workspace: &ws, Data: r.Payload})
			if errEncode != nil {
				i.logger.Warn("failed to encode an integration event", zap.Error(errEncode))
				ic.cursor = r.ID
				continue
			}
			if !c.enqueueWait(payload) {
				return sent, false
			}
			ic.cursor = r.ID
			sent++
			FramesSentTotal.Inc(FrameIntegrationEvent)
			IntegrationsEventsSentTotal.Inc(via)
		}
		if len(rows) < IntegrationEventsPage {
			return sent, true
		}
	}
}

// sendIntegrationFrame queues a frame to an integration's socket, waiting
// for room. False when the socket closed.
func (i *Instance) sendIntegrationFrame(c *client, frameType string, data any) bool {
	b, err := json.Marshal(data)
	if err != nil {
		return true
	}
	ws := c.integration.ticket.Workspace
	payload, err := json.Marshal(Frame{Type: frameType, Workspace: &ws, Data: b})
	if err != nil {
		return true
	}
	if !c.enqueueWait(payload) {
		return false
	}
	FramesSentTotal.Inc(frameType)
	return true
}

// checkIntegration checks the socket's integration: still valid, it sends
// the events stored since the last one sent (in case a wake was missed);
// revoked or off, it sends them, then closes the socket after them. A
// failed check keeps the socket open. False when the socket closes.
func (i *Instance) checkIntegration(ctx context.Context, c *client) bool {
	ic := c.integration
	i.integrationCheckMtx.RLock()
	check := i.integrationCheck
	i.integrationCheckMtx.RUnlock()
	err := ErrIntegrationRevoked
	if check != nil {
		err = check(ctx, ic.ticket.Workspace, ic.ticket.Integration, ic.ticket.Generation)
	}
	if _, open := i.sendIntegrationEvents(ctx, c, viaLive); !open {
		return false
	}
	switch {
	case err == nil:
		return true
	case errors.Is(err, ErrIntegrationRevoked):
		ic.finalCode, ic.finalReason = closeSessionEnded, reasonIntegrationRevoked
	case errors.Is(err, ErrIntegrationsOff):
		ic.finalCode, ic.finalReason = closeAccessRemoved, reasonIntegrationsOff
	default:
		i.logger.Warn("failed to check an integration's socket",
			zap.String("integration", ic.ticket.Integration.String()), zap.Error(err))
		return true
	}
	// The nil frame closes the socket once the events before it are
	// written.
	c.enqueueWait(nil)
	return false
}

// takeIntegrationSlot counts a new socket of an integration, across
// instances: false, and not counted, past [MaxIntegrationSockets]. Two
// sockets opening at once may both be refused, never both let past it.
func (i *Instance) takeIntegrationSlot(ctx context.Context, integration types.IDV7, slot string) (bool, error) {
	key := i.integrationSlotsKey(integration)
	now := time.Now()
	stale := strconv.FormatInt(now.Add(-IntegrationSlotTTL).Unix(), 10)
	if err := i.redis.ZRemRangeByScore(ctx, key, "-inf", "("+stale).Err(); err != nil {
		return false, err
	}
	if err := i.redis.ZAdd(ctx, key, redis.Z{Score: float64(now.Unix()), Member: slot}).Err(); err != nil {
		return false, err
	}
	n, err := i.redis.ZCount(ctx, key, "-inf", "+inf").Result()
	if err != nil {
		return false, err
	}
	if n > MaxIntegrationSockets {
		i.releaseIntegrationSlot(ctx, integration, slot)
		return false, nil
	}
	return true, nil
}

// refreshIntegrationSlot keeps a live socket counted (each pong).
func (i *Instance) refreshIntegrationSlot(ctx context.Context, c *client) {
	ic := c.integration
	if err := i.redis.ZAdd(ctx, i.integrationSlotsKey(ic.ticket.Integration),
		redis.Z{Score: float64(time.Now().Unix()), Member: ic.slot}).Err(); err != nil {
		i.logger.Warn("failed to refresh an integration's socket", zap.Error(err))
	}
}

// releaseIntegrationSlot stops counting a socket.
func (i *Instance) releaseIntegrationSlot(ctx context.Context, integration types.IDV7, slot string) {
	if err := i.redis.ZRem(ctx, i.integrationSlotsKey(integration), slot).Err(); err != nil {
		i.logger.Warn("failed to release an integration's socket", zap.Error(err))
	}
}

func (i *Instance) integrationSlotsKey(integration types.IDV7) string {
	return i.key("integration", integration.String(), "sockets")
}
