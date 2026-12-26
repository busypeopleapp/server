package callnodes

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

const (
	// stepTimeout caps what a connection does of one message.
	stepTimeout = 20 * time.Second
	// maxOutgoing caps the messages waiting for a node, or for its
	// acknowledgment: beyond, it is disconnected, and compares its rooms when
	// it comes back.
	maxOutgoing = 4096
)

// errStopped ends the connections when the API instance stops.
var errStopped = callcontrol.CloseError{Code: callcontrol.CloseStopping, Reason: "the API instance stops"}

// sent is a message a node has not acknowledged yet.
type sent struct {
	kind callcontrol.Type
	at   time.Time
	// config tells it carries the configuration, whose newest key is key.
	config bool
	key    string
}

// connection is a node connected to this API instance. Everything runs on
// its own goroutine but what the broker's handlers queue, under the lock.
type connection struct {
	control *Control
	nodes   *Instance
	conn    callcontrol.Conn
	id      types.IDV7
	keyHash []byte
	session types.IDV7
	logger  *zap.Logger

	mu sync.Mutex
	// rooms are the workspaces of the rooms open on the node, by call.
	rooms    map[types.IDV7]types.IDV7
	outgoing []callcontrol.Message
	stale    bool
	overflow bool
	stopping bool
	wake     chan struct{}

	kind repository.CallNodeKind
	// subscribed counts the rooms of the workspaces whose events come here.
	subscribed map[types.IDV7]int
	config     []byte
	sent       map[types.IDV7]sent
	// missing are the devices of the calls that the node did not have at the
	// last comparison.
	missing map[callDevice]struct{}
	// missingBots are the bots said connected that it did not have either.
	missingBots map[types.IDV7]struct{}
	recheck     *time.Timer
}

func newConnection(c *Control, conn callcontrol.Conn, node types.IDV7, keyHash []byte) *connection {
	session := types.NewIDV7Random()
	return &connection{
		control: c, nodes: c.nodes, conn: conn, id: node, keyHash: keyHash, session: session,
		logger:     c.logger.With(zap.Stringer("node", node), zap.Stringer("session", session)),
		rooms:      map[types.IDV7]types.IDV7{},
		wake:       make(chan struct{}, 1),
		subscribed: map[types.IDV7]int{},
		sent:       map[types.IDV7]sent{},
		missing:    map[callDevice]struct{}{},
	}
}

// refresh makes the connection check its node and configuration.
func (n *connection) refresh() { n.signal(func() { n.stale = true }) }

// stop ends the connection as the API instance stops.
func (n *connection) stop() { n.signal(func() { n.stopping = true }) }

// tell queues a message about a call, when the node has its room.
func (n *connection) tell(call types.IDV7, m callcontrol.Message) {
	n.signal(func() {
		if _, ok := n.rooms[call]; !ok {
			return
		}
		if len(n.outgoing) >= maxOutgoing {
			n.overflow = true
			return
		}
		n.outgoing = append(n.outgoing, m)
	})
}

func (n *connection) signal(change func()) {
	n.mu.Lock()
	change()
	n.mu.Unlock()
	select {
	case n.wake <- struct{}{}:
	default:
	}
}

// run carries the connection until it ends, then releases what it holds.
func (n *connection) run() {
	done := make(chan struct{})
	defer close(done)
	n.recheck = time.NewTimer(time.Hour)
	n.recheck.Stop()
	defer n.recheck.Stop()
	in := callcontrol.Receive(n.conn, done)
	err := n.greet(in)
	if err == nil {
		ControlNodes.Inc(string(n.kind))
		n.logger.Info("call node connected", zap.String("kind", string(n.kind)))
		err = n.loop(in)
		ControlNodes.Dec(string(n.kind))
	}
	n.close(err)
	ctx, cancel := context.WithTimeout(context.Background(), stepTimeout)
	defer cancel()
	for workspace := range n.subscribed {
		n.unsubscribe(ctx, workspace)
	}
}

// close tells the node why its connection ends.
func (n *connection) close(err error) {
	closed, ok := errors.AsType[callcontrol.CloseError](err)
	switch {
	case ok:
	case errors.Is(err, callcontrol.ErrInvalidMessage):
		closed = callcontrol.CloseError{Code: callcontrol.CloseInvalid, Reason: "invalid message"}
	default:
		closed = callcontrol.CloseError{Code: callcontrol.CloseFailure, Reason: "try again later"}
	}
	n.conn.Close(closed.Code, closed.Reason)
	n.logger.Info("call node disconnected", zap.Error(err), zap.Int("close_code", closed.Code))
}

// greet waits for hello, and answers it.
func (n *connection) greet(in <-chan callcontrol.Received) error {
	late := time.NewTimer(n.control.timings.Hello)
	defer late.Stop()
	for {
		select {
		case <-late.C:
			return invalid("no hello")
		case <-n.wake:
			n.mu.Lock()
			stopping := n.stopping
			n.mu.Unlock()
			if stopping {
				return errStopped
			}
		case r := <-in:
			if r.Err != nil {
				return r.Err
			}
			if r.Message.Type != callcontrol.TypeHello {
				return invalid("hello comes first")
			}
			ControlMessagesTotal.Inc("in", string(r.Message.Type))
			hello, err := callcontrol.Decode[callcontrol.Hello](r.Message)
			if err != nil {
				return err
			}
			if err = n.step(func(ctx context.Context) error { return n.welcome(ctx, hello) }); err != nil {
				return err
			}
			// What the broker told meanwhile.
			n.signal(func() {})
			return n.conn.Write(callcontrol.Ack(r.Message.ID))
		}
	}
}

func (n *connection) loop(in <-chan callcontrol.Received) error {
	refresh := time.NewTicker(n.control.timings.Refresh)
	defer refresh.Stop()
	for {
		var err error
		select {
		case r := <-in:
			if r.Err != nil {
				return r.Err
			}
			err = n.step(func(ctx context.Context) error { return n.handle(ctx, r.Message) })
		case <-n.wake:
			err = n.step(n.flush)
		case <-refresh.C:
			err = n.step(n.check)
		case <-n.recheck.C:
			err = n.send(callcontrol.TypeListRooms, nil)
		}
		if err != nil {
			return err
		}
	}
}

func (n *connection) step(do func(ctx context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), stepTimeout)
	defer cancel()
	return do(ctx)
}

// invalid ends a connection whose node does not follow the protocol.
func invalid(reason string) error {
	return callcontrol.CloseError{Code: callcontrol.CloseInvalid, Reason: reason}
}

// welcome saves the connection of the node, and answers with its
// configuration and what changed while it was away.
func (n *connection) welcome(ctx context.Context, hello callcontrol.Hello) error {
	row, err := n.save(ctx, hello)
	if err != nil {
		return err
	}
	n.kind = row.Kind
	answer := callcontrol.Welcome{}
	if n.kind == repository.CallNodeKindSfu {
		if err = n.resync(ctx, hello.Rooms, &answer); err != nil {
			return err
		}
	} else if len(hello.Rooms) > 0 {
		return invalid("a TURN server has no rooms")
	}
	if answer.Config, err = n.nodes.controlConfig(ctx, row); err != nil {
		return err
	}
	if n.config, err = json.Marshal(answer.Config); err != nil {
		return fmt.Errorf("failed to encode the configuration of a node: %w", err)
	}
	answer.Clock = time.Now()
	return n.sendConfig(callcontrol.TypeWelcome, answer, answer.Config)
}

// save writes the connection on the node's row: it replaces any other, and
// makes a new key the one of the node.
func (n *connection) save(ctx context.Context, hello callcontrol.Hello) (*repository.CallsNode, error) {
	var row *repository.CallsNode
	err := n.nodes.inTx(ctx, func(q repository.Querier, _ pgx.Tx) error {
		var err error
		if row, err = q.SelectCallNodeForUpdate(ctx, n.id); err != nil {
			return n.readError(err)
		}
		params := &repository.ConnectCallNodeParams{
			ID: n.id, KeyHash: row.KeyHash, NextKeyHash: row.NextKeyHash, Session: n.session,
			BootID: hello.BootID, PreviousBootID: row.PreviousBootID,
		}
		switch {
		case bytes.Equal(n.keyHash, row.KeyHash):
		case row.NextKeyHash != nil && bytes.Equal(n.keyHash, row.NextKeyHash):
			params.KeyHash, params.NextKeyHash = row.NextKeyHash, nil
		default:
			return errRevoked
		}
		var status Status
		if err = json.Unmarshal(row.Status, &status); err != nil {
			return fmt.Errorf("failed to decode the status of call node %s: %w", n.id, err)
		}
		if !row.BootID.Valid || row.BootID.IDV7 != hello.BootID {
			if row.PreviousBootID.Valid && row.PreviousBootID.IDV7 == hello.BootID {
				params.KeyConflictAt = db.FromTime(time.Now())
				n.logger.Error("two processes use the key of a call node: give each its own")
			}
			params.PreviousBootID = row.BootID
			status.Load = nil
		}
		status.Version, status.PublicIPs, status.Features = &hello.Version, hello.PublicIPs, hello.Features
		if params.Status, err = json.Marshal(status); err != nil {
			return fmt.Errorf("failed to encode the status of a node: %w", err)
		}
		if err = q.ConnectCallNode(ctx, params); err != nil {
			return db.Error(err)
		}
		return nil
	})
	return row, err
}

var (
	errRevoked  = callcontrol.CloseError{Code: callcontrol.CloseRevoked, Reason: "the node's key was revoked"}
	errReplaced = callcontrol.CloseError{
		Code: callcontrol.CloseReplaced, Reason: "another process connected with this key",
	}
)

// readError is the end of a connection whose node cannot be read: a deleted
// node is a revoked one.
func (n *connection) readError(err error) error {
	if db.IsErrNotFound(err) {
		return errRevoked
	}
	return db.Error(err)
}

// check ends the connection when its key was revoked or another replaced it,
// and sends the configuration when it changed.
func (n *connection) check(ctx context.Context) error {
	row, err := n.nodes.db.Write().GetRepository().SelectCallNode(ctx, n.id)
	if err != nil {
		if err = n.readError(err); errors.Is(err, errRevoked) {
			return err
		}
		n.logger.Warn("failed to check a connected call node", zap.Error(err))
		return nil
	}
	if !bytes.Equal(row.KeyHash, n.keyHash) {
		return errRevoked
	}
	if row.Session.IDV7 != n.session {
		return errReplaced
	}
	cfg, err := n.nodes.controlConfig(ctx, row)
	if err != nil {
		n.logger.Warn("failed to read the configuration of a call node", zap.Error(err))
		return nil
	}
	encoded, err := json.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("failed to encode the configuration of a node: %w", err)
	}
	if bytes.Equal(encoded, n.config) {
		return nil
	}
	n.config = encoded
	return n.sendConfig(callcontrol.TypeConfig, cfg, cfg)
}

// flush does what the broker's handlers queued.
func (n *connection) flush(ctx context.Context) error {
	n.mu.Lock()
	outgoing, stale := n.outgoing, n.stale
	n.outgoing, n.stale = nil, false
	stopping, overflow := n.stopping, n.overflow
	n.mu.Unlock()
	if stopping {
		return errStopped
	}
	if overflow {
		return errors.New("too many messages wait for the node")
	}
	for _, m := range outgoing {
		if err := n.write(m, sent{}); err != nil {
			return err
		}
	}
	if stale {
		return n.check(ctx)
	}
	return nil
}

func (n *connection) send(t callcontrol.Type, data any) error {
	m, err := callcontrol.NewMessage(t, data)
	if err != nil {
		return err
	}
	return n.write(m, sent{})
}

// sendConfig sends a message that carries the configuration.
func (n *connection) sendConfig(t callcontrol.Type, data any, cfg callcontrol.Config) error {
	m, err := callcontrol.NewMessage(t, data)
	if err != nil {
		return err
	}
	return n.write(m, sent{config: true, key: currentKey(cfg)})
}

func (n *connection) write(m callcontrol.Message, s sent) error {
	if len(n.sent) >= maxOutgoing {
		return errors.New("the node acknowledges nothing")
	}
	s.kind, s.at = m.Type, time.Now()
	n.sent[m.ID] = s
	ControlMessagesTotal.Inc("out", string(m.Type))
	return n.conn.Write(m)
}

// handle runs a message of the node. One that failed ends the connection
// without acknowledgment: the node sends it again on the next.
func (n *connection) handle(ctx context.Context, m callcontrol.Message) error {
	switch m.Type { //nolint:exhaustive // any other is refused
	case callcontrol.TypeAck, callcontrol.TypeLoad:
	case callcontrol.TypeRoomOpened, callcontrol.TypeRoomClosed, callcontrol.TypeDeviceLeft,
		callcontrol.TypeQuotaReached, callcontrol.TypeRooms, callcontrol.TypeBotState, callcontrol.TypeAudioRefused:
		if n.kind != repository.CallNodeKindSfu {
			return invalid("a TURN server has no calls")
		}
	default:
		ControlMessagesTotal.Inc("in", "invalid")
		return invalid("unknown message")
	}
	ControlMessagesTotal.Inc("in", string(m.Type))
	if m.Type == callcontrol.TypeAck {
		return n.acked(ctx, m.ID)
	}
	if err := n.dispatch(ctx, m); err != nil {
		return err
	}
	return n.conn.Write(callcontrol.Ack(m.ID))
}

func (n *connection) dispatch(ctx context.Context, m callcontrol.Message) error {
	switch m.Type { //nolint:exhaustive // only those handle let through come here
	case callcontrol.TypeLoad:
		return decoded(ctx, m, n.load)
	case callcontrol.TypeRoomOpened:
		return decoded(ctx, m, n.roomOpened)
	case callcontrol.TypeRoomClosed:
		return decoded(ctx, m, n.roomClosed)
	case callcontrol.TypeDeviceLeft:
		return decoded(ctx, m, n.deviceLeft)
	case callcontrol.TypeQuotaReached:
		return decoded(ctx, m, n.quotaReached)
	case callcontrol.TypeBotState:
		return decoded(ctx, m, n.botState)
	case callcontrol.TypeAudioRefused:
		return decoded(ctx, m, n.audioRefused)
	default:
		return decoded(ctx, m, n.compareAgain)
	}
}

func decoded[T any](ctx context.Context, m callcontrol.Message, run func(context.Context, T) error) error {
	data, err := callcontrol.Decode[T](m)
	if err != nil {
		return err
	}
	return run(ctx, data)
}

// acked measures how long a message took, and saves the newest key the node
// holds.
func (n *connection) acked(ctx context.Context, id types.IDV7) error {
	s, ok := n.sent[id]
	if !ok {
		return nil
	}
	delete(n.sent, id)
	ControlAckSeconds.Since(s.at, string(s.kind))
	if !s.config {
		return nil
	}
	if err := n.nodes.db.Write().GetRepository().SetCallNodeAckedKey(ctx, &repository.SetCallNodeAckedKeyParams{
		ID: n.id, Session: n.session, AckedKey: db.NullString(s.key),
	}); err != nil {
		n.logger.Warn("failed to save the key a call node holds", zap.Error(err))
		return db.Error(err)
	}
	return nil
}

// load saves how busy the node is, a sign of life.
func (n *connection) load(ctx context.Context, l callcontrol.Load) error {
	encoded, err := json.Marshal(Load{At: time.Now(), Relays: l.Relays, BandwidthOut: l.BandwidthOut, CPU: l.CPU})
	if err != nil {
		return fmt.Errorf("failed to encode the load of a node: %w", err)
	}
	saved, err := n.nodes.db.Write().GetRepository().SaveCallNodeLoad(ctx, &repository.SaveCallNodeLoadParams{
		ID: n.id, Session: n.session, Load: encoded,
	})
	if err != nil {
		// The next one comes soon: calls are better off connected.
		n.logger.Warn("failed to save the load of a call node", zap.Error(err))
		return nil
	}
	if saved == 0 {
		return n.check(ctx)
	}
	return nil
}

// roomOpened starts sending the events of a call to the node, or tells it
// that the call is over. The node learns of the bots of the call.
func (n *connection) roomOpened(ctx context.Context, r callcontrol.RoomRef) error {
	if err := n.open(ctx, r); err != nil {
		return err
	}
	// Read after the subscription: a call that ends from now on is told.
	call, err := n.call(ctx, r.Workspace, r.Call)
	if err != nil {
		return err
	}
	if call != nil && !call.EndedAt.Valid {
		return n.sendBots(ctx, r.Call)
	}
	ended := callcontrol.CallEnded{Call: r.Call, Reason: endedReason}
	if call != nil && call.EndReason.Valid {
		ended.Reason = string(call.EndReason.ChatCallEnd)
	}
	return n.send(callcontrol.TypeCallEnded, ended)
}

func (n *connection) roomClosed(ctx context.Context, r callcontrol.RoomRef) error {
	n.mu.Lock()
	workspace, ok := n.rooms[r.Call]
	delete(n.rooms, r.Call)
	n.mu.Unlock()
	if !ok {
		return nil
	}
	n.subscribed[workspace]--
	if n.subscribed[workspace] <= 0 {
		delete(n.subscribed, workspace)
		n.unsubscribe(ctx, workspace)
	}
	return nil
}

// open notes a room of the node, and subscribes to its workspace's events.
func (n *connection) open(ctx context.Context, r callcontrol.RoomRef) error {
	n.mu.Lock()
	_, known := n.rooms[r.Call]
	n.mu.Unlock()
	if known {
		return nil
	}
	if n.subscribed[r.Workspace] == 0 {
		if err := n.control.broker.Subscribe(ctx, broker.ChannelChat, r.Workspace.String()); err != nil {
			return fmt.Errorf("failed to receive the events of a workspace: %w", err)
		}
	}
	n.subscribed[r.Workspace]++
	n.mu.Lock()
	n.rooms[r.Call] = r.Workspace
	n.mu.Unlock()
	return nil
}

func (n *connection) unsubscribe(ctx context.Context, workspace types.IDV7) {
	if err := n.control.broker.Unsubscribe(ctx, broker.ChannelChat, workspace.String()); err != nil {
		n.logger.Warn("failed to stop receiving the events of a workspace", zap.Error(err),
			zap.Stringer("workspace", workspace))
	}
}

// call reads a call of the node; nil when it is not placed there.
func (n *connection) call(ctx context.Context, workspace, id types.IDV7) (*repository.SelectCallOfNodeRow, error) {
	row, err := n.nodes.db.Write().GetRepository().SelectCallOfNode(ctx, &repository.SelectCallOfNodeParams{
		Workspace: workspace, ID: id, Node: n.id,
	})
	if db.IsErrNotFound(err) {
		n.logger.Warn("a call node told about a call that is not placed there", zap.Stringer("call", id))
		return nil, nil //nolint:nilnil // not a call of this node
	}
	if err != nil {
		n.logger.Warn("failed to read a call of a node", zap.Error(err))
		return nil, db.Error(err)
	}
	return row, nil
}

// deviceLeft makes a device the node lost leave its call.
func (n *connection) deviceLeft(ctx context.Context, d callcontrol.DeviceLeft) error {
	call, err := n.call(ctx, d.Workspace, d.Call)
	if err != nil || call == nil || call.EndedAt.Valid {
		return err
	}
	return n.publish(
		ctx,
		messages.NewCallDeviceLeft(call.Workspace, call.Chat.IDV7, call.ID, d.User, d.Device, d.Guest),
	)
}

// quotaReached ends a call out of call hours.
func (n *connection) quotaReached(ctx context.Context, q callcontrol.QuotaReached) error {
	call, err := n.call(ctx, q.Workspace, q.Call)
	if err != nil || call == nil || call.EndedAt.Valid {
		return err
	}
	return n.publish(ctx, messages.NewCallQuotaReached(call.Workspace, call.Chat.IDV7, call.ID))
}

// sendBots tells the node about the bots of a call.
func (n *connection) sendBots(ctx context.Context, call types.IDV7) error {
	bots, err := n.bots(ctx, []types.IDV7{call})
	if err != nil {
		return err
	}
	changes, err := n.botChanges(ctx, []types.IDV7{call}, bots)
	if err != nil {
		return err
	}
	for _, c := range changes {
		if err = n.send(callcontrol.TypeBotChanged, c); err != nil {
			return err
		}
	}
	return nil
}

// botState saves whether the node has a bot.
func (n *connection) botState(ctx context.Context, b callcontrol.BotState) error {
	call, err := n.call(ctx, b.Workspace, b.Call)
	if err != nil || call == nil || call.EndedAt.Valid {
		return err
	}
	return n.publish(ctx, messages.NewCallBotState(call.Workspace, call.ID, b.Bot, b.Connected, b.At))
}

// audioRefused records what a person refused with the node.
func (n *connection) audioRefused(ctx context.Context, r callcontrol.AudioRefused) error {
	call, err := n.call(ctx, r.Workspace, r.Call)
	if err != nil || call == nil || call.EndedAt.Valid {
		return err
	}
	return n.publish(
		ctx,
		messages.NewCallAudioRefused(call.Workspace, call.ID, r.Bot, r.User, r.Guest, r.Number),
	)
}

// publish saves a message in the outbox: once done, the node may forget it.
func (n *connection) publish(ctx context.Context, m messages.Message) error {
	if _, err := n.control.broker.Publish(ctx, broker.ChannelNormal, m); err != nil {
		return fmt.Errorf("failed to publish the event of a call node: %w", err)
	}
	return nil
}
