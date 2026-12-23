package realtime

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"busypeople.tech/server/pkg/types"
)

// ClientFrameHandler handles a frame a client sent about one of the
// workspaces of its socket. The socket's read loop waits for it.
type ClientFrameHandler func(ctx context.Context, user, workspace types.IDV7, frame Frame)

// relayed is a frame relayed between instances through Redis, or, with
// End, sessions whose sockets close.
type relayed struct {
	Origin    types.IDV7   `json:"origin"`
	Workspace types.IDV7   `json:"workspace"`
	Users     []types.IDV7 `json:"users"`
	Frame     Frame        `json:"frame"`
	End       *endedRelay  `json:"end,omitempty"`
}

// endedRelay names sessions whose sockets close, and why.
type endedRelay struct {
	Sessions []types.IDV7 `json:"sessions"`
	Reason   string       `json:"reason"`
}

// nopPubSub stands in for Redis pub/sub when the cache store has none:
// relayed frames then only reach the local sockets.
type nopPubSub struct {
	ch chan *redis.Message
}

// HandleClientFrames sets the handler of a client frame type, replacing
// any previous one. Frames of that type must name a workspace of the
// socket.
func (i *Instance) HandleClientFrames(frameType string, h ClientFrameHandler) {
	i.frameHandlersMtx.Lock()
	defer i.frameHandlersMtx.Unlock()
	i.frameHandlers[frameType] = h
}

// RemoveClientFrames removes the handler of a client frame type.
func (i *Instance) RemoveClientFrames(frameType string) {
	i.frameHandlersMtx.Lock()
	defer i.frameHandlersMtx.Unlock()
	delete(i.frameHandlers, frameType)
}

// Relay sends a frame to the sockets of `users` in a workspace on every
// instance: directly to the local ones, through Redis pub/sub to the
// others. Nothing is stored: a frame missed is lost (typing, call
// signals).
func (i *Instance) Relay(ctx context.Context, workspace types.IDV7, users []types.IDV7, frame Frame) error {
	if len(users) == 0 || i.disabled {
		return nil
	}
	i.SendToUsers(workspace, users, frame)
	payload, err := json.Marshal(relayed{Origin: i.id, Workspace: workspace, Users: users, Frame: frame})
	if err != nil {
		return fmt.Errorf("failed to encode relayed frame: %w", err)
	}
	if err = i.redis.Publish(ctx, i.relayChannel(workspace), payload).Err(); err != nil {
		return fmt.Errorf("failed to relay frame: %w", err)
	}
	FramesRelayedTotal.Inc()
	return nil
}

// EndSessions closes the sockets of ended sessions of a user with
// closeSessionEnded and the reason, and sends sessions.changed to the
// user's other sockets, on every instance: relayed through one workspace
// of the user, which reaches all of their sockets, once. `change` is the id
// of the change the frame tells of.
func (i *Instance) EndSessions(
	ctx context.Context,
	workspace, user types.IDV7,
	sessions []types.IDV7,
	reason string,
	change types.IDV7,
) error {
	if i.disabled {
		return nil
	}
	frame := Frame{ID: &change, Type: FrameSessionsChanged}
	i.closeSessions(user, sessions, reason)
	i.SendToUsers(workspace, []types.IDV7{user}, frame)
	payload, err := json.Marshal(relayed{
		Origin: i.id, Workspace: workspace, Users: []types.IDV7{user},
		Frame: frame,
		End:   &endedRelay{Sessions: sessions, Reason: reason},
	})
	if err != nil {
		return fmt.Errorf("failed to encode ended sessions: %w", err)
	}
	if err = i.redis.Publish(ctx, i.relayChannel(workspace), payload).Err(); err != nil {
		return fmt.Errorf("failed to relay ended sessions: %w", err)
	}
	FramesRelayedTotal.Inc()
	return nil
}

func (n nopPubSub) Subscribe(context.Context, ...string) error   { return nil }
func (n nopPubSub) Unsubscribe(context.Context, ...string) error { return nil }

func (n nopPubSub) Channel(...redis.ChannelOption) <-chan *redis.Message { return n.ch }

func (n nopPubSub) Close() error { return nil }

// clientFrameHandler returns the handler of a client frame type.
func (i *Instance) clientFrameHandler(frameType string) ClientFrameHandler {
	i.frameHandlersMtx.RLock()
	defer i.frameHandlersMtx.RUnlock()
	return i.frameHandlers[frameType]
}

// runRelay delivers the frames other instances relay, until the instance
// stops.
func (i *Instance) runRelay(messages <-chan *redis.Message) {
	for {
		select {
		case <-i.runningCtx.Done():
			return
		case msg, ok := <-messages:
			if !ok {
				return
			}
			i.deliverRelayed(msg.Payload)
		}
	}
}

func (i *Instance) deliverRelayed(payload string) {
	var r relayed
	if err := json.Unmarshal([]byte(payload), &r); err != nil {
		i.logger.Warn("invalid relayed frame", zap.Error(err))
		return
	}
	if r.Origin == i.id {
		return
	}
	if r.End != nil {
		for _, u := range r.Users {
			i.closeSessions(u, r.End.Sessions, r.End.Reason)
		}
	}
	i.SendToUsers(r.Workspace, r.Users, r.Frame)
}

// closeSessions closes the local sockets of ended sessions of a user, with
// the reason as close text.
func (i *Instance) closeSessions(user types.IDV7, sessions []types.IDV7, reason string) {
	i.clientsMtx.RLock()
	var list []*client
	for c := range i.byUser[user] {
		if slices.Contains(sessions, c.session) {
			list = append(list, c)
		}
	}
	i.clientsMtx.RUnlock()
	for _, c := range list {
		c.close(closeSessionEnded, reason)
	}
}

// relayWorkspace is a workspace of the user to relay through: a socket is
// indexed under each of its user's workspaces, so one reaches them all.
// False when the user has none.
func (i *Instance) relayWorkspace(ctx context.Context, user types.IDV7) (types.IDV7, bool, error) {
	workspaces, err := i.workspaces.GetUserWorkspaces(ctx, user)
	if err != nil {
		return types.IDV7{}, false, fmt.Errorf("failed to list a user's workspaces: %w", err)
	}
	if len(workspaces) == 0 {
		return types.IDV7{}, false, nil
	}
	return workspaces[0].ID(), true, nil
}

func (i *Instance) relayChannel(workspace types.IDV7) string {
	return i.key("relay", workspace.String())
}
