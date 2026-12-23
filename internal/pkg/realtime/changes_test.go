package realtime_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/pkg/types"
)

func TestChangeFromEnvelope(t *testing.T) {
	ws, user, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	at := time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)
	users := []types.IDV7{user}
	tests := []struct {
		msg      messages.Message
		frame    string
		data     string
		everyone bool
		own      bool
	}{
		{msg: messages.NewProjectEvent(ws, id, "t", nil, nil), frame: "project.event",
			data: `{"type":"t","project":"` + id.String() + `"}`, everyone: true},
		{msg: messages.NewProjectEvent(ws, id, "t", nil, users), frame: "project.event",
			data: `{"type":"t","project":"` + id.String() + `"}`},
		{msg: messages.NewProjectGroupEvent(ws, id, "t", nil, users), frame: "project_group.event",
			data: `{"type":"t","group":"` + id.String() + `"}`},
		{msg: &messages.ProjectsAccessChanged{WorkspaceID: ws, UserID: user, Lost: []types.IDV7{id}},
			frame: "projects.access.changed", data: `{"gained":[],"lost":["` + id.String() + `"]}`},
		{msg: &messages.ProjectsFavoritesChanged{WorkspaceID: ws, UserID: user, ProjectID: id, Favorite: true},
			frame: "projects.favorites.changed", data: `{"project":"` + id.String() + `","favorite":true}`},
		{msg: messages.NewCalendarEvent(ws, id, "t", nil), frame: "calendar.event",
			data: `{"type":"t","calendar":"` + id.String() + `"}`, everyone: true},
		{msg: messages.NewDocumentEvent(ws, "t", nil), frame: "document.event", data: `{"type":"t"}`, everyone: true},
		{msg: messages.NewUsersDocumentEvent(ws, users, "t", nil), frame: "document.event", data: `{"type":"t"}`},
		{msg: messages.NewNotificationCreated(ws, users, "k"), frame: "notification", data: `{"kind":"k"}`},
		{msg: &messages.NotificationsRead{WorkspaceID: ws, UserID: user, IDs: []types.IDV7{id}},
			frame: "notifications.read", data: `{"ids":["` + id.String() + `"]}`},
		{msg: &messages.NotificationsRead{WorkspaceID: ws, UserID: user}, frame: "notifications.read",
			data: `{"all":true}`},
		{msg: &messages.WorkspaceMemberUpdated{WorkspaceID: ws, UserID: user, FirstName: "Ada"},
			frame:    "workspace.member.updated",
			data:     `{"user":"` + user.String() + `","first_name":"Ada","position":null,"picture":null}`,
			everyone: true},
		{msg: &messages.WorkspaceMemberErased{WorkspaceID: ws, UserID: user}, frame: "workspace.member_erased",
			data: `{"user":"` + user.String() + `"}`, everyone: true},
		{msg: &messages.WorkspaceStateChanged{WorkspaceID: ws, State: "locked"}, frame: "workspace.state",
			data: `{"state":"locked"}`, everyone: true},
		{msg: &messages.WorkspaceEmojiChanged{WorkspaceID: ws, Action: "added", Shortcode: "s", CreatedAt: at},
			frame: "workspace.emoji", data: `{"action":"added","shortcode":"s","created_at":"2026-12-23T08:00:00Z"}`,
			everyone: true},
		{msg: &messages.IntegrationChanged{WorkspaceID: ws, IntegrationID: id, Admins: users},
			frame: "workspace.integration.updated", data: `{"id":"` + id.String() + `"}`},
		{msg: &messages.IntegrationChanged{WorkspaceID: ws, IntegrationID: id, Admins: users, Removed: true},
			frame: "workspace.integration.deleted", data: `{"id":"` + id.String() + `"}`},
		{msg: messages.NewUserUpdated(user, nil, "fr_FR"), frame: "user.updated",
			data: `{"user":"` + user.String() + `","time_zone":null,"locale":"fr_FR"}`, own: true},
		{msg: messages.NewE2EEIdentityUpdated(user, 3, messages.E2EEDeviceAdded, types.NullIDV7{}),
			frame: "e2ee.updated", data: `{"version":3}`, own: true},
		{msg: &messages.SessionStarted{UserID: user, SessionID: id}, frame: "sessions.changed", own: true},
		{msg: &messages.SessionRenamed{UserID: user, SessionID: id}, frame: "sessions.changed", own: true},
		{msg: &messages.SessionsEnded{UserID: user, Reason: "signed_out"}, frame: "sessions.changed", own: true},
	}
	for _, tt := range tests {
		t.Run(tt.msg.GetType().String(), func(t *testing.T) {
			env, err := messages.NewEnvelope(broker.ChannelChat.String(), tt.msg, types.NullIDV7{})
			require.NoError(t, err)
			c, ok, err := realtime.ChangeFromEnvelope(env)
			require.NoError(t, err)
			require.True(t, ok)
			assert.Equal(t, tt.frame, c.Frame.Type)
			assert.Equal(t, env.ID, *c.Frame.ID)
			assert.Equal(t, tt.everyone, c.Everyone)
			if !tt.everyone {
				assert.Equal(t, users, c.Users)
			}
			if tt.own {
				assert.Nil(t, c.Frame.Workspace)
			} else {
				assert.Equal(t, ws, *c.Frame.Workspace)
			}
			if tt.data == "" {
				assert.Empty(t, c.Frame.Data)
			} else {
				assert.JSONEq(t, tt.data, string(c.Frame.Data))
			}
		})
	}

	t.Run("an integration's change without admins is told to no one", func(t *testing.T) {
		env, err := messages.NewEnvelope(broker.ChannelChat.String(),
			&messages.IntegrationChanged{WorkspaceID: ws, IntegrationID: id}, types.NullIDV7{})
		require.NoError(t, err)
		c, ok, err := realtime.ChangeFromEnvelope(env)
		require.NoError(t, err)
		assert.True(t, ok)
		assert.False(t, c.Everyone)
		assert.Empty(t, c.Users)
	})

	t.Run("presence carries no change to catch up on", func(t *testing.T) {
		env, err := messages.NewEnvelope(broker.ChannelChat.String(), &messages.PresenceChanged{}, types.NullIDV7{})
		require.NoError(t, err)
		_, ok, err := realtime.ChangeFromEnvelope(env)
		require.NoError(t, err)
		assert.False(t, ok)
	})
}
