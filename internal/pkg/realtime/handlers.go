package realtime

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
)

const (
	handlerPresence          = "realtime_presence"
	handlerDisconnect        = "realtime_disconnect"
	handlerMemberRemoved     = "realtime_member_removed"
	handlerWorkspaceDeleted  = "realtime_workspace_deleted"
	handlerProjectEvent      = "realtime_project_event"
	handlerProjectGroupEvent = "realtime_project_group_event"
	handlerProjectsAccess    = "realtime_projects_access"
	handlerProjectsFavorites = "realtime_projects_favorites"
	handlerCalendarEvent     = "realtime_calendar_event"
	handlerDocumentEvent     = "realtime_document_event"
	handlerNotification      = "realtime_notification"
	handlerNotificationsRead = "realtime_notifications_read"
	handlerUserUpdated       = "realtime_user_updated"
	handlerE2EEUpdated       = "realtime_e2ee_updated"
	handlerMemberUpdated     = "realtime_member_updated"
	handlerWorkspaceState    = "realtime_workspace_state"
	handlerMemberErased      = "realtime_member_erased"
	handlerWorkspaceEmoji    = "realtime_workspace_emoji"
	handlerIntegration       = "realtime_integration"
	handlerIntegrationEvent  = "realtime_integration_event"
	handlerSessionRenamed    = "realtime_session_renamed"
	handlerSessionStarted    = "realtime_session_started"
	handlerSessionsEnded     = "realtime_sessions_ended"
)

// projectEventData is the data of a project event frame: what changed,
// in which project. Clients read the changed objects back through REST.
type projectEventData struct {
	Type    string          `json:"type"`
	Project string          `json:"project"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// projectGroupEventData is the data of a project group event frame: what
// changed, in which group. Clients read the changed objects back through
// REST.
type projectGroupEventData struct {
	Type  string          `json:"type"`
	Group string          `json:"group"`
	Data  json.RawMessage `json:"data,omitempty"`
}

// projectsAccessData is the data of a projects access frame: the ids of
// the projects a user gained and lost, both always lists.
type projectsAccessData struct {
	Gained []string `json:"gained"`
	Lost   []string `json:"lost"`
}

// projectsFavoritesData is the data of a projects favorites frame: the
// project, and whether it is a favorite now.
type projectsFavoritesData struct {
	Project  string `json:"project"`
	Favorite bool   `json:"favorite"`
}

// calendarEventData is the data of a calendar event frame: what changed,
// in which calendar. Clients read the changed objects back through REST.
type calendarEventData struct {
	Type     string          `json:"type"`
	Calendar string          `json:"calendar"`
	Data     json.RawMessage `json:"data,omitempty"`
}

// documentEventData is the data of a document event frame: what changed.
// Clients read the changed objects back through REST.
type documentEventData struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data,omitempty"`
}

// integrationData is the data of an integration frame: which one.
// Admins read it back through REST.
type integrationData struct {
	ID string `json:"id"`
}

// notificationData is the data of a notification frame: its kind. Clients
// read their notifications back through REST.
type notificationData struct {
	Kind string `json:"kind"`
}

// notificationsReadData is the data of a notifications.read frame: the
// notifications marked read, or all of those of the workspace.
type notificationsReadData struct {
	IDs []string `json:"ids,omitempty"`
	All bool     `json:"all,omitempty"`
}

// e2eeUpdatedData is the data of an e2ee.updated frame: the version of
// the user's identity after the change. Clients read it back through REST.
type e2eeUpdatedData struct {
	Version int32 `json:"version"`
}

// userUpdatedData is the data of a user.updated frame: the user's
// preferences after the change.
type userUpdatedData struct {
	User     string  `json:"user"`
	TimeZone *string `json:"time_zone"`
	Locale   string  `json:"locale,omitempty"`
}

// workspaceStateData is the data of a workspace state frame.
type workspaceStateData struct {
	State string `json:"state"`
}

// memberErasedData is the data of a member erased frame.
type memberErasedData struct {
	User string `json:"user"`
}

// workspaceEmojiData is the data of a workspace emoji frame: the action
// and the shortcode, with the file, creator and creation date of an added
// emoji.
type workspaceEmojiData struct {
	Action    string     `json:"action"`
	Shortcode string     `json:"shortcode"`
	File      *string    `json:"file,omitempty"`
	CreatedBy *string    `json:"created_by,omitempty"`
	CreatedAt *time.Time `json:"created_at,omitempty"`
}

// memberUpdatedData is the data of a workspace member update frame: the
// member's workspace names, position and picture after the change.
type memberUpdatedData struct {
	User       string  `json:"user"`
	Title      string  `json:"title,omitempty"`
	FirstName  string  `json:"first_name,omitempty"`
	MiddleName string  `json:"middle_name,omitempty"`
	LastName   string  `json:"last_name,omitempty"`
	Nickname   string  `json:"nickname,omitempty"`
	Position   *string `json:"position"`
	// Picture is the member's profile picture, null without one.
	Picture *pictureData `json:"picture"`
	// Bot is set for an integration's bot, whose integration may have
	// changed: clients read the member again for its bot block.
	Bot bool `json:"bot,omitempty"`
}

// pictureData is a member's profile picture in a frame.
type pictureData struct {
	ID    string `json:"id"`
	Color string `json:"color"`
}

// presenceData is the data of a presence frame.
type presenceData struct {
	User     string  `json:"user"`
	Status   string  `json:"status"`
	LastSeen *string `json:"last_seen,omitempty"`
	Auto     bool    `json:"auto,omitempty"`
}

func (i *Instance) registerHandlers() error {
	if err := i.broker.RegisterHandler(handlerPresence, broker.ChannelChat, messages.TypePresenceChanged,
		i.handlePresenceChanged); err != nil {
		return err
	}
	if err := i.broker.RegisterHandler(handlerDisconnect, broker.ChannelChat, messages.TypeRealtimeDisconnect,
		i.handleDisconnect); err != nil {
		return err
	}
	if err := i.registerProjectHandlers(); err != nil {
		return err
	}
	if err := i.broker.RegisterHandler(handlerCalendarEvent, broker.ChannelCalendars, messages.TypeCalendarEvent,
		i.handleChange); err != nil {
		return err
	}
	if err := i.broker.RegisterHandler(handlerDocumentEvent, broker.ChannelDocuments, messages.TypeDocumentEvent,
		i.handleChange); err != nil {
		return err
	}
	if err := i.broker.RegisterHandler(handlerNotification, broker.ChannelNotifications,
		messages.TypeNotificationCreated, i.handleChange); err != nil {
		return err
	}
	if err := i.broker.RegisterHandler(handlerNotificationsRead, broker.ChannelNotifications,
		messages.TypeNotificationsRead, i.handleChange); err != nil {
		return err
	}
	if err := i.broker.RegisterHandler(handlerUserUpdated, broker.ChannelNormal, messages.TypeUserUpdated,
		i.handleOwnChange); err != nil {
		return err
	}
	if err := i.broker.RegisterHandler(handlerE2EEUpdated, broker.ChannelNormal, messages.TypeE2EEIdentityUpdated,
		i.handleOwnChange); err != nil {
		return err
	}
	if err := i.broker.RegisterHandler(handlerMemberUpdated, broker.ChannelChat, messages.TypeWorkspaceMemberUpdated,
		i.handleChange); err != nil {
		return err
	}
	if err := i.broker.RegisterHandler(handlerWorkspaceState, broker.ChannelChat, messages.TypeWorkspaceStateChanged,
		i.handleChange); err != nil {
		return err
	}
	if err := i.broker.RegisterHandler(handlerMemberErased, broker.ChannelChat, messages.TypeWorkspaceMemberErased,
		i.handleChange); err != nil {
		return err
	}
	if err := i.broker.RegisterHandler(handlerWorkspaceEmoji, broker.ChannelChat, messages.TypeWorkspaceEmojiChanged,
		i.handleChange); err != nil {
		return err
	}
	if err := i.broker.RegisterHandler(handlerIntegration, broker.ChannelChat, messages.TypeIntegrationChanged,
		i.handleIntegration); err != nil {
		return err
	}
	if err := i.broker.RegisterHandler(handlerIntegrationEvent, broker.ChannelChat,
		messages.TypeIntegrationEventStored, i.handleIntegrationEvent); err != nil {
		return err
	}
	if err := i.broker.RegisterHandler(handlerMemberRemoved, broker.ChannelNormal, messages.TypeWorkspaceRemovedMember,
		i.handleMemberRemoved); err != nil {
		return err
	}
	if err := i.broker.RegisterHandler(handlerSessionStarted, broker.ChannelNormal, messages.TypeSessionStarted,
		i.handleOwnChange); err != nil {
		return err
	}
	if err := i.broker.RegisterHandler(handlerSessionRenamed, broker.ChannelNormal, messages.TypeSessionRenamed,
		i.handleOwnChange); err != nil {
		return err
	}
	if err := i.broker.RegisterHandler(handlerSessionsEnded, broker.ChannelNormal, messages.TypeSessionsEnded,
		i.handleSessionsEnded); err != nil {
		return err
	}
	return i.broker.RegisterHandler(handlerWorkspaceDeleted, broker.ChannelNormal, messages.TypeWorkspaceDeleted,
		i.handleWorkspaceDeleted)
}

// registerProjectHandlers registers the handlers of the projects channel.
func (i *Instance) registerProjectHandlers() error {
	if err := i.broker.RegisterHandler(handlerProjectEvent, broker.ChannelProjects, messages.TypeProjectEvent,
		i.handleChange); err != nil {
		return err
	}
	if err := i.broker.RegisterHandler(handlerProjectGroupEvent, broker.ChannelProjects,
		messages.TypeProjectGroupEvent, i.handleChange); err != nil {
		return err
	}
	if err := i.broker.RegisterHandler(handlerProjectsAccess, broker.ChannelProjects,
		messages.TypeProjectsAccessChanged, i.handleChange); err != nil {
		return err
	}
	return i.broker.RegisterHandler(handlerProjectsFavorites, broker.ChannelProjects,
		messages.TypeProjectsFavoritesChanged, i.handleChange)
}

func (i *Instance) unregisterHandlers() {
	i.broker.UnregisterHandler(handlerPresence, broker.ChannelChat, messages.TypePresenceChanged)
	i.broker.UnregisterHandler(handlerDisconnect, broker.ChannelChat, messages.TypeRealtimeDisconnect)
	i.broker.UnregisterHandler(handlerProjectEvent, broker.ChannelProjects, messages.TypeProjectEvent)
	i.broker.UnregisterHandler(handlerProjectGroupEvent, broker.ChannelProjects, messages.TypeProjectGroupEvent)
	i.broker.UnregisterHandler(handlerProjectsAccess, broker.ChannelProjects, messages.TypeProjectsAccessChanged)
	i.broker.UnregisterHandler(handlerProjectsFavorites, broker.ChannelProjects, messages.TypeProjectsFavoritesChanged)
	i.broker.UnregisterHandler(handlerCalendarEvent, broker.ChannelCalendars, messages.TypeCalendarEvent)
	i.broker.UnregisterHandler(handlerDocumentEvent, broker.ChannelDocuments, messages.TypeDocumentEvent)
	i.broker.UnregisterHandler(handlerNotification, broker.ChannelNotifications, messages.TypeNotificationCreated)
	i.broker.UnregisterHandler(handlerNotificationsRead, broker.ChannelNotifications, messages.TypeNotificationsRead)
	i.broker.UnregisterHandler(handlerUserUpdated, broker.ChannelNormal, messages.TypeUserUpdated)
	i.broker.UnregisterHandler(handlerE2EEUpdated, broker.ChannelNormal, messages.TypeE2EEIdentityUpdated)
	i.broker.UnregisterHandler(handlerMemberUpdated, broker.ChannelChat, messages.TypeWorkspaceMemberUpdated)
	i.broker.UnregisterHandler(handlerWorkspaceState, broker.ChannelChat, messages.TypeWorkspaceStateChanged)
	i.broker.UnregisterHandler(handlerMemberErased, broker.ChannelChat, messages.TypeWorkspaceMemberErased)
	i.broker.UnregisterHandler(handlerWorkspaceEmoji, broker.ChannelChat, messages.TypeWorkspaceEmojiChanged)
	i.broker.UnregisterHandler(handlerIntegration, broker.ChannelChat, messages.TypeIntegrationChanged)
	i.broker.UnregisterHandler(handlerIntegrationEvent, broker.ChannelChat, messages.TypeIntegrationEventStored)
	i.broker.UnregisterHandler(handlerMemberRemoved, broker.ChannelNormal, messages.TypeWorkspaceRemovedMember)
	i.broker.UnregisterHandler(handlerSessionStarted, broker.ChannelNormal, messages.TypeSessionStarted)
	i.broker.UnregisterHandler(handlerSessionRenamed, broker.ChannelNormal, messages.TypeSessionRenamed)
	i.broker.UnregisterHandler(handlerSessionsEnded, broker.ChannelNormal, messages.TypeSessionsEnded)
	i.broker.UnregisterHandler(handlerWorkspaceDeleted, broker.ChannelNormal, messages.TypeWorkspaceDeleted)
}

// handlePresenceChanged forwards a presence change to the workspace's local
// sockets.
func (i *Instance) handlePresenceChanged(_ context.Context, _ pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.PresenceChanged](env)
	if err != nil {
		return err
	}
	d := presenceData{User: msg.UserID.String(), Status: msg.Status, Auto: msg.Auto}
	if msg.LastSeen != nil {
		s := msg.LastSeen.UTC().Format(time.RFC3339)
		d.LastSeen = &s
	}
	data, err := json.Marshal(d)
	if err != nil {
		return err
	}
	ws := msg.WorkspaceID
	i.SendToWorkspace(ws, Frame{Type: FramePresence, Workspace: &ws, Data: data})
	return nil
}

// handleDisconnect closes the local sockets of a user removed from a
// workspace, or of every member of a deleted workspace.
func (i *Instance) handleDisconnect(_ context.Context, _ pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.RealtimeDisconnect](env)
	if err != nil {
		return err
	}
	if msg.WholeWorkspace {
		i.DisconnectWorkspace(msg.WorkspaceID, closeAccessRemoved, "workspace deleted")
		return nil
	}
	i.DisconnectUser(msg.UserID, closeAccessRemoved, "removed from a workspace")
	return nil
}

// handleWorkspaceDeleted runs once per deletion (normal channel) and fans
// it out to the instances that have sockets for the workspace.
func (i *Instance) handleWorkspaceDeleted(ctx context.Context, _ pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.WorkspaceDeleted](env)
	if err != nil {
		return err
	}
	if _, err = i.broker.Publish(ctx, broker.ChannelChat,
		messages.NewRealtimeDisconnectWorkspace(msg.WorkspaceID),
		broker.WithRoutingKey(msg.WorkspaceID.String()),
		broker.WithImmediate(),
	); err != nil {
		return fmt.Errorf("failed to fan out the workspace deletion: %w", err)
	}
	return nil
}

// handleMemberRemoved runs once per removal (normal channel) and fans it out
// to the instances that have sockets for the workspace.
func (i *Instance) handleMemberRemoved(ctx context.Context, _ pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.WorkspaceRemovedMember](env)
	if err != nil {
		return err
	}
	if _, err = i.broker.Publish(ctx, broker.ChannelChat,
		messages.NewRealtimeDisconnect(msg.WorkspaceID, msg.UserID),
		broker.WithRoutingKey(msg.WorkspaceID.String()),
		broker.WithImmediate(),
	); err != nil {
		return fmt.Errorf("failed to fan out the member removal: %w", err)
	}
	return nil
}

// handleChange forwards a live change of a workspace to the local sockets
// of those it is told to.
func (i *Instance) handleChange(_ context.Context, _ pgx.Tx, env *messages.Envelope) error {
	c, ok, err := ChangeFromEnvelope(env)
	if err != nil || !ok {
		return err
	}
	ws := *c.Frame.Workspace
	if c.Everyone {
		i.SendToWorkspace(ws, c.Frame)
		return nil
	}
	i.SendToUsers(ws, c.Users, c.Frame)
	return nil
}

// handleIntegration tells a workspace's admins on this instance that one
// of its integrations was added, changed or removed, and has the
// integration's sockets on this instance check it.
func (i *Instance) handleIntegration(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.IntegrationChanged](env)
	if err != nil {
		return err
	}
	i.checkIntegrationSockets(msg.IntegrationID)
	return i.handleChange(ctx, tx, env)
}

// handleOwnChange runs once per change of a user (normal channel) and
// relays it to the user's own sockets, on every instance, so their other
// devices and tabs follow. A socket is indexed under each of its user's
// workspaces, so relaying through one of them reaches them all, once.
func (i *Instance) handleOwnChange(ctx context.Context, _ pgx.Tx, env *messages.Envelope) error {
	c, ok, err := ChangeFromEnvelope(env)
	if err != nil || !ok || i.disabled {
		return err
	}
	ws, ok, err := i.relayWorkspace(ctx, c.Users[0])
	if err != nil || !ok {
		return err
	}
	return i.Relay(ctx, ws, c.Users, c.Frame)
}

// handleSessionsEnded runs once per end (normal channel): on every
// instance, the ended sessions' sockets close with the reason, and the
// user's other sockets get a sessions.changed frame. Sockets of a user
// with no workspace are reached on this instance only; elsewhere, the
// session check closes them within [SessionCheckPeriod].
func (i *Instance) handleSessionsEnded(ctx context.Context, _ pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.SessionsEnded](env)
	if err != nil {
		return err
	}
	if i.disabled {
		return nil
	}
	i.closeSessions(msg.UserID, msg.SessionIDs, msg.Reason)
	ws, ok, err := i.relayWorkspace(ctx, msg.UserID)
	if err != nil || !ok {
		return err
	}
	return i.EndSessions(ctx, ws, msg.UserID, msg.SessionIDs, msg.Reason, env.ID)
}
