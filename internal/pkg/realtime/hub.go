package realtime

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/gorilla/websocket"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/pkg/types"
)

// routedChannels are the broker channels whose events realtime delivers;
// an instance subscribes to them for each workspace it has sockets for.
var routedChannels = []broker.Channel{
	broker.ChannelChat,
	broker.ChannelProjects,
	broker.ChannelCalendars,
	broker.ChannelDocuments,
	broker.ChannelNotifications,
}

// Serve takes over an upgraded socket for a user's session. It loads the
// user's workspaces, subscribes this instance to their events, marks the
// user online and starts the socket's read and write loops. It returns
// once the socket is running; the socket lives until the client leaves,
// the session ends or the server stops. With `lastEventID`, the socket is
// first sent the changes since, or a FrameGap; a FrameReady always comes
// before the live frames.
func (i *Instance) Serve(
	ctx context.Context,
	conn *websocket.Conn,
	user, session types.IDV7,
	lastEventID *types.IDV7,
) error {
	if i.disabled {
		return ErrDisabled
	}
	list, err := i.workspaces.GetUserWorkspaces(ctx, user)
	if err != nil {
		return fmt.Errorf("failed to load the user's workspaces: %w", err)
	}
	wss := make([]types.IDV7, 0, len(list))
	for _, w := range list {
		wss = append(wss, w.ID())
	}

	c := newClient(conn, user, session, wss)
	// The next cursor, taken before anything is read or missed.
	cursor := types.NewIDV7Random()
	if lastEventID != nil {
		c.holding = true
	} else {
		i.queue(c, dataFrame(FrameReady, readyData{LastEventID: cursor}))
	}
	if err = i.register(ctx, c); err != nil {
		i.unregister(c)
		return err
	}
	i.touchPresence(ctx, user, true)

	SocketsOpen.Inc()
	SocketsOpenedTotal.Inc()
	go i.writeLoop(c)
	go i.readLoop(c)
	if lastEventID != nil {
		go i.catchUp(c, *lastEventID, cursor)
	}
	return nil
}

// SendToWorkspace sends a frame to every local socket of a workspace's
// members.
func (i *Instance) SendToWorkspace(workspace types.IDV7, frame Frame) {
	i.send(frame, func() []*client {
		return collect(i.byWorkspace[workspace])
	})
}

// SendToUsers sends a frame to the local sockets of some users, for a
// workspace they belong to.
func (i *Instance) SendToUsers(workspace types.IDV7, users []types.IDV7, frame Frame) {
	i.send(frame, func() []*client {
		var out []*client
		for _, u := range users {
			for c := range i.byUser[u] {
				if c.inWorkspace(workspace) {
					out = append(out, c)
				}
			}
		}
		return out
	})
}

// HasWorkspace tells whether this instance has sockets for a workspace,
// so handlers can skip work for workspaces nobody here listens to.
func (i *Instance) HasWorkspace(workspace types.IDV7) bool {
	i.clientsMtx.RLock()
	defer i.clientsMtx.RUnlock()
	return len(i.byWorkspace[workspace]) > 0
}

// DisconnectWorkspace closes every local socket of a workspace's members,
// and of its integrations. Clients reconnect and get a fresh view of their
// workspaces.
func (i *Instance) DisconnectWorkspace(workspace types.IDV7, code int, reason string) {
	i.clientsMtx.RLock()
	list := collect(i.byWorkspace[workspace])
	for _, set := range i.byIntegration {
		for c := range set {
			if c.inWorkspace(workspace) {
				list = append(list, c)
			}
		}
	}
	i.clientsMtx.RUnlock()
	for _, c := range list {
		c.close(code, reason)
	}
}

// DisconnectUser closes every local socket of a user. Clients reconnect
// and get a fresh view of their workspaces.
func (i *Instance) DisconnectUser(user types.IDV7, code int, reason string) {
	i.clientsMtx.RLock()
	list := collect(i.byUser[user])
	i.clientsMtx.RUnlock()
	for _, c := range list {
		c.close(code, reason)
	}
}

func (i *Instance) send(frame Frame, targets func() []*client) {
	payload, err := json.Marshal(frame)
	if err != nil {
		i.logger.Warn("failed to encode frame", zap.Error(err))
		return
	}
	i.clientsMtx.RLock()
	list := targets()
	i.clientsMtx.RUnlock()
	for _, c := range list {
		if !c.enqueue(payload) {
			FramesDroppedTotal.Inc()
			c.close(closePolicy, "client too slow")
			continue
		}
		FramesSentTotal.Inc(frame.Type)
	}
}

// register indexes a client and subscribes this instance to the
// workspaces it is the first local socket of. An integration's socket is
// indexed by its integration only, and counts for the subscription of its
// workspace, whose broker messages bring its events and changes.
func (i *Instance) register(ctx context.Context, c *client) error {
	i.clientsMtx.Lock()
	if c.integration != nil {
		addTo(i.byIntegration, c.integration.ticket.Integration, c)
	} else {
		addTo(i.byUser, c.user, c)
		for _, ws := range c.workspaces {
			addTo(i.byWorkspace, ws, c)
		}
	}
	i.clientsMtx.Unlock()

	i.subsMtx.Lock()
	defer i.subsMtx.Unlock()
	for _, ws := range c.workspaces {
		if err := i.holdSubscription(ctx, ws); err != nil {
			return err
		}
		c.subscribed = append(c.subscribed, ws)
	}
	return nil
}

// holdSubscription counts one more local socket of a workspace, and
// subscribes this instance to it for the first one. A workspace that could
// not be subscribed to is not counted. The caller holds subsMtx.
func (i *Instance) holdSubscription(ctx context.Context, ws types.IDV7) error {
	if t, pending := i.unsubTimers[ws]; pending {
		// Still subscribed: cancel the pending unsubscription.
		t.Stop()
		delete(i.unsubTimers, ws)
	} else if i.subs[ws] == 0 {
		if err := i.subscribe(ctx, ws); err != nil {
			return err
		}
	}
	i.subs[ws]++
	return nil
}

// subscribe subscribes this instance to a workspace's events and relayed
// frames: all of them, or none.
func (i *Instance) subscribe(ctx context.Context, ws types.IDV7) error {
	for n, ch := range routedChannels {
		if err := i.broker.Subscribe(ctx, ch, ws.String()); err != nil {
			i.unsubscribe(ws, routedChannels[:n])
			return fmt.Errorf("failed to subscribe to workspace events: %w", err)
		}
	}
	if err := i.pubsub.Subscribe(ctx, i.relayChannel(ws)); err != nil {
		i.unsubscribe(ws, routedChannels)
		return fmt.Errorf("failed to subscribe to relayed frames: %w", err)
	}
	return nil
}

// unsubscribe releases a workspace's events on some channels.
func (i *Instance) unsubscribe(ws types.IDV7, channels []broker.Channel) {
	for _, ch := range channels {
		if err := i.broker.Unsubscribe(i.runningCtx, ch, ws.String()); err != nil {
			i.logger.Warn("failed to unsubscribe from workspace events",
				zap.String("workspace", ws.String()), zap.Error(err))
		}
	}
}

// unregister forgets a client and schedules the unsubscription of the
// workspaces it was the last local socket of.
func (i *Instance) unregister(c *client) {
	i.clientsMtx.Lock()
	if c.integration != nil {
		removeFrom(i.byIntegration, c.integration.ticket.Integration, c)
	} else {
		removeFrom(i.byUser, c.user, c)
		for _, ws := range c.workspaces {
			removeFrom(i.byWorkspace, ws, c)
		}
	}
	for _, k := range c.watched {
		removeWatcher(i.byWatch, k, c)
	}
	c.watched = nil
	i.clientsMtx.Unlock()
	if c.integration != nil {
		i.releaseIntegrationSlot(
			context.WithoutCancel(i.runningCtx),
			c.integration.ticket.Integration,
			c.integration.slot,
		)
	}

	i.subsMtx.Lock()
	defer i.subsMtx.Unlock()
	// Only what this socket holds: registering it may have failed halfway.
	for _, ws := range c.subscribed {
		i.subs[ws]--
		if i.subs[ws] > 0 {
			continue
		}
		delete(i.subs, ws)
		var t *time.Timer
		t = time.AfterFunc(UnsubscribeGrace, func() { i.expireSubscription(ws, t) })
		i.unsubTimers[ws] = t
	}
	c.subscribed = nil
}

// expireSubscription unsubscribes from a workspace whose grace period
// ended without a new local socket.
func (i *Instance) expireSubscription(ws types.IDV7, t *time.Timer) {
	i.subsMtx.Lock()
	defer i.subsMtx.Unlock()
	if i.unsubTimers[ws] != t || i.subs[ws] > 0 {
		return
	}
	delete(i.unsubTimers, ws)
	i.unsubscribe(ws, routedChannels)
	if err := i.pubsub.Unsubscribe(i.runningCtx, i.relayChannel(ws)); err != nil {
		i.logger.Warn("failed to unsubscribe from relayed frames",
			zap.String("workspace", ws.String()), zap.Error(err))
	}
}

func addTo(index map[types.IDV7]map[*client]struct{}, key types.IDV7, c *client) {
	set, ok := index[key]
	if !ok {
		set = map[*client]struct{}{}
		index[key] = set
	}
	set[c] = struct{}{}
}

func removeFrom(index map[types.IDV7]map[*client]struct{}, key types.IDV7, c *client) {
	set, ok := index[key]
	if !ok {
		return
	}
	delete(set, c)
	if len(set) == 0 {
		delete(index, key)
	}
}

func collect(set map[*client]struct{}) []*client {
	out := make([]*client, 0, len(set))
	for c := range set {
		out = append(out, c)
	}
	return out
}
