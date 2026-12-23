package realtime

import (
	"encoding/json"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// Change is a live change members' sockets are told of, read from the
// broker message that carries it: sent live, and stored for the clients
// that were away (see the changes package).
type Change struct {
	// Frame is what the sockets get; its id is the message's.
	Frame Frame
	// Everyone tells every member of the frame's workspace; Users are not
	// read then.
	Everyone bool
	// Users are the only ones told, none when empty.
	Users []types.IDV7
}

// ChangeFromEnvelope reads the live change a broker message carries. False
// for the messages that carry none: those members' sockets are not told
// of, and those a client that was away doesn't catch up on here (presence
// is read again, chats keep their own log).
func ChangeFromEnvelope(env *messages.Envelope) (Change, bool, error) {
	for _, r := range changeReaders {
		if r.of != env.Type {
			continue
		}
		c, data, err := r.read(env)
		if err != nil {
			return Change{}, false, err
		}
		if data != nil {
			if c.Frame.Data, err = json.Marshal(data); err != nil {
				return Change{}, false, err
			}
		}
		c.Frame.ID = new(env.ID)
		return c, true, nil
	}
	return Change{}, false, nil
}

// changeReader reads the live change of a type of message, and its frame's
// data (nil without any).
type changeReader struct {
	of   messages.Type
	read func(env *messages.Envelope) (Change, any, error)
}

// changeReaders read the messages that carry a live change. Those of
// calendars and documents carry identifiers only, so they go to everyone:
// clients read the change back through REST, which shows each of them what
// they may see.
var changeReaders = []changeReader{
	// Projects.
	reader(func(m *messages.ProjectEvent) (Change, any) {
		return toRecipients(FrameProjectEvent, m.WorkspaceID, m.Recipients),
			projectEventData{Type: m.EventType, Project: m.ProjectID.String(), Data: m.Data}
	}),
	reader(func(m *messages.ProjectGroupEvent) (Change, any) {
		return toRecipients(FrameProjectGroupEvent, m.WorkspaceID, m.Recipients),
			projectGroupEventData{Type: m.EventType, Group: m.GroupID.String(), Data: m.Data}
	}),
	reader(func(m *messages.ProjectsAccessChanged) (Change, any) {
		return toUsers(FrameProjectsAccessChanged, m.WorkspaceID, m.UserID), projectsAccessData{
			Gained: slicesteroid.Map(m.Gained, types.IDV7.String),
			Lost:   slicesteroid.Map(m.Lost, types.IDV7.String),
		}
	}),
	reader(func(m *messages.ProjectsFavoritesChanged) (Change, any) {
		return toUsers(FrameProjectsFavoritesChanged, m.WorkspaceID, m.UserID),
			projectsFavoritesData{Project: m.ProjectID.String(), Favorite: m.Favorite}
	}),

	// Calendars, documents and notifications.
	reader(func(m *messages.CalendarEvent) (Change, any) {
		return inWorkspace(FrameCalendarEvent, m.WorkspaceID),
			calendarEventData{Type: m.EventType, Calendar: m.CalendarID.String(), Data: m.Data}
	}),
	reader(func(m *messages.DocumentEvent) (Change, any) {
		return toRecipients(FrameDocumentEvent, m.WorkspaceID, m.Users),
			documentEventData{Type: m.EventType, Data: m.Data}
	}),
	reader(func(m *messages.NotificationCreated) (Change, any) {
		return toUsers(FrameNotification, m.WorkspaceID, m.Recipients...), notificationData{Kind: m.Kind}
	}),
	reader(func(m *messages.NotificationsRead) (Change, any) {
		return toUsers(FrameNotificationsRead, m.WorkspaceID, m.UserID),
			notificationsReadData{IDs: slicesteroid.Map(m.IDs, types.IDV7.String), All: len(m.IDs) == 0}
	}),

	// The workspace, its members, emoji and integrations.
	reader(func(m *messages.WorkspaceMemberUpdated) (Change, any) {
		return inWorkspace(FrameMemberUpdated, m.WorkspaceID), memberUpdated(m)
	}),
	reader(func(m *messages.WorkspaceMemberErased) (Change, any) {
		return inWorkspace(FrameMemberErased, m.WorkspaceID), memberErasedData{User: m.UserID.String()}
	}),
	reader(func(m *messages.WorkspaceStateChanged) (Change, any) {
		return inWorkspace(FrameWorkspaceState, m.WorkspaceID), workspaceStateData{State: m.State}
	}),
	reader(func(m *messages.WorkspaceEmojiChanged) (Change, any) {
		return inWorkspace(FrameWorkspaceEmoji, m.WorkspaceID), emojiChanged(m)
	}),
	reader(func(m *messages.IntegrationChanged) (Change, any) {
		frame := FrameIntegrationUpdated
		if m.Removed {
			frame = FrameIntegrationDeleted
		}
		return toUsers(frame, m.WorkspaceID, m.Admins...), integrationData{ID: m.IntegrationID.String()}
	}),

	// A user's own, whatever their workspaces.
	reader(func(m *messages.UserUpdated) (Change, any) {
		return ownChange(FrameUserUpdated, m.UserID),
			userUpdatedData{User: m.UserID.String(), TimeZone: m.TimeZone, Locale: m.Locale}
	}),
	reader(func(m *messages.E2EEIdentityUpdated) (Change, any) {
		return ownChange(FrameE2EEUpdated, m.UserID), e2eeUpdatedData{Version: m.Version}
	}),
	reader(func(m *messages.SessionStarted) (Change, any) {
		return ownChange(FrameSessionsChanged, m.UserID), nil
	}),
	reader(func(m *messages.SessionRenamed) (Change, any) {
		return ownChange(FrameSessionsChanged, m.UserID), nil
	}),
	reader(func(m *messages.SessionsEnded) (Change, any) {
		return ownChange(FrameSessionsChanged, m.UserID), nil
	}),
}

// reader is the [changeReader] of the messages of type T.
func reader[T messages.Message](read func(T) (Change, any)) changeReader {
	var zero T
	return changeReader{of: zero.GetType(), read: func(env *messages.Envelope) (Change, any, error) {
		msg, err := messages.FromEnvelope[T](env)
		if err != nil {
			return Change{}, nil, err
		}
		c, data := read(msg)
		return c, data, nil
	}}
}

// inWorkspace is a change told to every member of a workspace.
func inWorkspace(frameType string, workspace types.IDV7) Change {
	return Change{Frame: Frame{Type: frameType, Workspace: &workspace}, Everyone: true}
}

// toUsers is a change told to some members of a workspace only.
func toUsers(frameType string, workspace types.IDV7, users ...types.IDV7) Change {
	return Change{Frame: Frame{Type: frameType, Workspace: &workspace}, Users: users}
}

// toRecipients is a change told to its recipients, or to every member of
// the workspace without any.
func toRecipients(frameType string, workspace types.IDV7, recipients []types.IDV7) Change {
	if len(recipients) == 0 {
		return inWorkspace(frameType, workspace)
	}
	return toUsers(frameType, workspace, recipients...)
}

// ownChange is a change told to a user's own sockets, in no workspace.
func ownChange(frameType string, user types.IDV7) Change {
	return Change{Frame: Frame{Type: frameType}, Users: []types.IDV7{user}}
}

// memberUpdated is the data of a member's update.
func memberUpdated(msg *messages.WorkspaceMemberUpdated) memberUpdatedData {
	data := memberUpdatedData{
		User: msg.UserID.String(), Title: msg.Title, FirstName: msg.FirstName, MiddleName: msg.MiddleName,
		LastName: msg.LastName, Nickname: msg.Nickname, Position: msg.Position, Bot: msg.Bot,
	}
	if msg.Picture != nil {
		data.Picture = &pictureData{ID: msg.Picture.ID.String(), Color: msg.Picture.Color}
	}
	return data
}

// emojiChanged is the data of a custom emoji's change.
func emojiChanged(msg *messages.WorkspaceEmojiChanged) workspaceEmojiData {
	data := workspaceEmojiData{Action: msg.Action, Shortcode: msg.Shortcode}
	if msg.File.Valid {
		data.File = new(msg.File.IDV7.String())
	}
	if msg.CreatedBy.Valid {
		data.CreatedBy = new(msg.CreatedBy.IDV7.String())
	}
	if !msg.CreatedAt.IsZero() {
		data.CreatedAt = new(msg.CreatedAt)
	}
	return data
}
