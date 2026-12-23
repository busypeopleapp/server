package changes_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func TestInstance_Record(t *testing.T) {
	ws, user, other, project := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	inWorkspace := types.NewNullIDV7FromIDV7(&ws)
	taskData := []byte(`{"type":"task.updated","project":"` + project.String() + `","data":{"id":"x"}}`)

	tests := []struct {
		name      string
		channel   broker.Channel
		msg       messages.Message
		workspace types.NullIDV7
		frame     string
		data      []byte
		audiences []types.IDV7
	}{
		{
			name: "a public project's change goes to its workspace, once", channel: broker.ChannelProjects,
			msg:       messages.NewProjectEvent(ws, project, "task.updated", []byte(`{"id":"x"}`), nil),
			workspace: inWorkspace, frame: realtime.FrameProjectEvent, data: taskData, audiences: []types.IDV7{ws},
		},
		{
			name: "a private project's change goes to each recipient", channel: broker.ChannelProjects,
			msg: messages.NewProjectEvent(ws, project, "task.updated", []byte(`{"id":"x"}`),
				[]types.IDV7{user, other}),
			workspace: inWorkspace, frame: realtime.FrameProjectEvent, data: taskData,
			audiences: []types.IDV7{user, other},
		},
		{
			name: "a user's own change is in no workspace", channel: broker.ChannelNormal,
			msg:   &messages.SessionStarted{UserID: user, SessionID: other},
			frame: realtime.FrameSessionsChanged, audiences: []types.IDV7{user},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			i, m := getInstance(t)
			env := envelope(t, tt.channel, tt.msg)
			m.write.ExpectBegin()
			tx, err := m.write.Begin(t.Context())
			require.NoError(t, err)
			m.write.ExpectExec("-- name: InsertRealtimeChanges").
				WithArgs(env.ID, tt.workspace, tt.frame, tt.data, pgxmock.AnyArg(), tt.audiences).
				WillReturnResult(pgxmock.NewResult("INSERT", int64(len(tt.audiences))))
			recorded := testhelpers.WatchMetric(t, "bp_realtime_changes_recorded_total", "type", tt.frame)
			require.NoError(t, i.Record(t.Context(), tx, env))
			recorded(float64(len(tt.audiences)))
			require.NoError(t, m.write.ExpectationsWereMet())
		})
	}

	t.Run("messages without a live change store nothing", func(t *testing.T) {
		i, _ := getInstance(t)
		require.NoError(t, i.Record(t.Context(), nil, envelope(t, broker.ChannelNormal, messages.NewUserLogin(user))))
	})

	t.Run("an integration's change without admins is told to no one", func(t *testing.T) {
		i, _ := getInstance(t)
		require.NoError(t, i.Record(t.Context(), nil, envelope(t, broker.ChannelChat,
			&messages.IntegrationChanged{WorkspaceID: ws, IntegrationID: other})))
	})

	t.Run("a member's erasure deletes their stored names", func(t *testing.T) {
		i, m := getInstance(t)
		env := envelope(t, broker.ChannelChat, &messages.WorkspaceMemberErased{WorkspaceID: ws, UserID: user})
		m.write.ExpectExec("-- name: DeleteRealtimeMemberChanges").
			WithArgs(ws, realtime.FrameMemberUpdated, user).WillReturnResult(pgxmock.NewResult("DELETE", 2))
		m.write.ExpectExec("-- name: InsertRealtimeChanges").
			WithArgs(env.ID, inWorkspace, realtime.FrameMemberErased, []byte(`{"user":"`+user.String()+`"}`),
				pgxmock.AnyArg(), []types.IDV7{ws}).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		require.NoError(t, i.Record(t.Context(), nil, env))
		require.NoError(t, m.write.ExpectationsWereMet())
	})

	t.Run("a message that cannot be read stores nothing, without failing", func(t *testing.T) {
		i, _ := getInstance(t)
		env := envelope(t, broker.ChannelNormal, &messages.SessionStarted{UserID: user, SessionID: other})
		env.Data = []byte(`{`)
		require.NoError(t, i.Record(t.Context(), nil, env))
	})

	t.Run("a failure is returned, so the change is not published", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectExec("-- name: InsertRealtimeChanges").WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(),
			pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).WillReturnError(assert.AnError)
		require.ErrorIs(t, i.Record(
			t.Context(),
			nil,
			envelope(
				t,
				broker.ChannelNormal,
				&messages.SessionStarted{UserID: user, SessionID: other},
			),
		), assert.AnError)
	})
}
