package realtime

import (
	"encoding/json"

	"busypeople.tech/server/pkg/types"
)

// Frame types sent by the server.
const (
	// FrameChatEvent carries a chat change (phase 1).
	FrameChatEvent = "chat.event"
	// FrameProjectEvent carries a board or task change.
	FrameProjectEvent = "project.event"
	// FrameProjectGroupEvent carries a change of a project group, its
	// members or its own label categories.
	FrameProjectGroupEvent = "project_group.event"
	// FrameProjectsAccessChanged tells a user's own sockets they gained or
	// lost projects through a project group.
	FrameProjectsAccessChanged = "projects.access.changed"
	// FrameProjectsFavoritesChanged tells a user's own sockets they added a
	// project to their favorites or removed it.
	FrameProjectsFavoritesChanged = "projects.favorites.changed"
	// FrameCalendarEvent carries a calendar or event change.
	FrameCalendarEvent = "calendar.event"
	// FrameDocumentEvent carries a change of the documents tree, an access
	// or a page's content.
	FrameDocumentEvent = "document.event"
	// FrameNotification tells a member they were notified.
	FrameNotification = "notification"
	// FrameNotificationsRead tells a member's own sockets they marked
	// notifications read, on any device.
	FrameNotificationsRead = "notifications.read"
	// FrameUserUpdated tells a user's own sockets their preferences changed.
	FrameUserUpdated = "user.updated"
	// FrameE2EEUpdated tells a user's own sockets their end-to-end
	// encryption identity changed: a device added (linked) or revoked, a
	// new identity, an account restored, a key backup set up or removed.
	FrameE2EEUpdated = "e2ee.updated"
	// FrameMemberUpdated tells a workspace's sockets a member's names or
	// position changed.
	FrameMemberUpdated = "workspace.member.updated"
	// FrameSessionsChanged tells a user's own sockets one of their sessions
	// started or ended: an open sessions list reads it back.
	FrameSessionsChanged = "sessions.changed"
	// FrameWorkspaceState tells a workspace's sockets an instance admin set
	// its state: active, read_only or locked.
	FrameWorkspaceState = "workspace.state"
	// FrameMemberErased tells a workspace's sockets a former member's data
	// was erased: their messages and comments are tombstones, their work is
	// a former member's.
	FrameMemberErased = "workspace.member_erased"
	// FrameWorkspaceEmoji tells a workspace's sockets a custom emoji was
	// added or deleted.
	FrameWorkspaceEmoji = "workspace.emoji"
	// FrameIntegrationUpdated tells a workspace's admins an integration
	// was added or changed: they read it back through REST.
	FrameIntegrationUpdated = "workspace.integration.updated"
	// FrameIntegrationDeleted tells a workspace's admins an integration
	// was removed.
	FrameIntegrationDeleted = "workspace.integration.deleted"
	// FrameIntegrationEvent carries an event to an integration's socket:
	// `data` is the event, as its webhook body.
	FrameIntegrationEvent = "integration.event"
	// FrameIntegrationGap tells an integration's socket its catch-up is
	// incomplete: the last event id it gave is no longer stored (past the
	// retention) or unknown. Live events follow.
	FrameIntegrationGap = "integration.gap"
	// FrameIntegrationReady tells an integration's socket the catch-up is
	// over: live events follow.
	FrameIntegrationReady = "integration.ready"
	// FrameGap tells a member's socket its catch-up is incomplete: changes
	// since the last event id it gave may be missing. The client reloads
	// what it shows.
	FrameGap = "realtime.gap"
	// FrameReady tells a member's socket the catch-up is over, or that it
	// asked for none: live frames follow. It carries the client's cursor.
	FrameReady = "realtime.ready"
	// FramePresence carries a user's presence change.
	FramePresence = "presence"
	// FrameFormUpdated tells a person that a form of a bot they opened
	// changed (`{id, state, submission}`): their apps read it again.
	FrameFormUpdated = "form.updated"
	// FrameTyping tells that someone is typing in a chat.
	FrameTyping = "typing"
	// FrameCallSignal relays a call signaling message (reserved).
	FrameCallSignal = "call.signal"
	// FramePong answers a client ping.
	FramePong = "pong"
	// FrameError reports a frame the server could not handle.
	FrameError = "error"
)

// Frame types sent by clients.
const (
	// FramePing asks for a pong.
	FramePing = "ping"
	// FrameHeartbeat keeps the user's presence online.
	FrameHeartbeat = "presence.heartbeat"
	// FrameIdle tells the socket's user is idle there (no input for a
	// while, the screen locked): once all their sockets are, they are away.
	FrameIdle = "presence.idle"
	// FrameActive tells the socket's user is back: they are online again,
	// unless they chose a status. A socket is active until it says idle.
	FrameActive = "presence.active"
	// FrameChatWatch follows the events of a chat the user is not a
	// member of but may read (a public channel preview).
	FrameChatWatch = "chat.watch"
	// FrameChatUnwatch stops following a watched chat.
	FrameChatUnwatch = "chat.unwatch"
)

// Frame is a JSON message on a realtime socket.
type Frame struct {
	// ID is the id of the change a frame tells of, a UUIDv7 kept for the
	// clients that were away; none on the other frames (chat events,
	// presence, typing...).
	ID        *types.IDV7     `json:"id,omitempty"`
	Type      string          `json:"type"`
	Workspace *types.IDV7     `json:"workspace,omitempty"`
	Chat      *types.IDV7     `json:"chat,omitempty"`
	Seq       *int64          `json:"seq,omitempty"`
	Data      json.RawMessage `json:"data,omitempty"`
}

// errorData is the data of an error frame.
type errorData struct {
	Code string `json:"code"`
}
