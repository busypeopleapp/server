package chats_test

import (
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/pkg/types"
)

// expectWorkspaceMember expects the membership read and locked, `active` or not.
func expectWorkspaceMember(conn pgxmock.PgxCommonIface, ws, user types.IDV7, active bool) {
	conn.ExpectQuery("-- name: LockWorkspaceMembership").WithArgs(ws, user).
		WillReturnRows(conn.NewRows([]string{"active"}).AddRow(active))
}

func TestInstance_OnWorkspaceMemberChanged(t *testing.T) {
	ws, user, peer := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	direct := func(state repository.ChatState) testChat {
		return testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindDirect,
			visibility: repository.ChatVisibilityClosed, state: state}
	}

	t.Run("leaving makes the user's direct chats read-only", func(t *testing.T) {
		i, m := getInstance(t)
		a, b := direct(repository.ChatStateClosed), direct(repository.ChatStateClosed)
		m.write.ExpectBegin()
		expectWorkspaceMember(m.write, ws, user, false)
		m.write.ExpectQuery("-- name: CloseUserDirectChats").WithArgs(ws, user).
			WillReturnRows(m.write.NewRows(chatColumns).AddRow(a.values()...).AddRow(b.values()...))
		expectDirectMembers(m.write, a, user, peer)
		expectEvent(m, a, 4, chats.EventChatUpdated)
		expectDirectMembers(m.write, b, user, peer)
		expectEvent(m, b, 9, chats.EventChatUpdated)
		m.write.ExpectCommit()
		expectFlush(m, 2)
		require.NoError(t, i.OnWorkspaceMemberChanged(t.Context(), ws, user, false))
	})

	t.Run("coming back reopens them", func(t *testing.T) {
		i, m := getInstance(t)
		a := direct(repository.ChatStateOpen)
		m.write.ExpectBegin()
		expectWorkspaceMember(m.write, ws, user, true)
		m.write.ExpectQuery("-- name: ReopenUserDirectChats").WithArgs(ws, user).
			WillReturnRows(m.write.NewRows(chatColumns).AddRow(a.values()...))
		expectDirectMembers(m.write, a, user, peer)
		expectEvent(m, a, 5, chats.EventChatUpdated)
		expectJoinDefault(m, ws, user, false)
		m.write.ExpectCommit()
		expectFlush(m, 1)
		require.NoError(t, i.OnWorkspaceMemberChanged(t.Context(), ws, user, true))
	})

	t.Run("nothing to change, nothing published", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		expectWorkspaceMember(m.write, ws, user, true)
		m.write.ExpectQuery("-- name: ReopenUserDirectChats").WithArgs(ws, user).
			WillReturnRows(m.write.NewRows(chatColumns))
		expectJoinDefault(m, ws, user, false)
		m.write.ExpectCommit()
		require.NoError(t, i.OnWorkspaceMemberChanged(t.Context(), ws, user, true))
	})

	t.Run("a removal handled once they are back changes nothing", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		expectWorkspaceMember(m.write, ws, user, true)
		m.write.ExpectCommit()
		require.NoError(t, i.OnWorkspaceMemberChanged(t.Context(), ws, user, false))
	})

	t.Run("an addition handled once they left again changes nothing", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		expectWorkspaceMember(m.write, ws, user, false)
		m.write.ExpectCommit()
		require.NoError(t, i.OnWorkspaceMemberChanged(t.Context(), ws, user, true))
	})

	t.Run("an erased membership closes them", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: LockWorkspaceMembership").WithArgs(ws, user).WillReturnError(errNoRows)
		m.write.ExpectQuery("-- name: CloseUserDirectChats").WithArgs(ws, user).
			WillReturnRows(m.write.NewRows(chatColumns))
		m.write.ExpectCommit()
		require.NoError(t, i.OnWorkspaceMemberChanged(t.Context(), ws, user, false))
	})

	t.Run("a membership that cannot be read is an error", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: LockWorkspaceMembership").WithArgs(ws, user).WillReturnError(assert.AnError)
		m.write.ExpectRollback()
		require.Error(t, i.OnWorkspaceMemberChanged(t.Context(), ws, user, false))
	})
}

// Test_WorkspaceAddedBotHandler checks the handler of WorkspaceAddedBot
// opens the bot's direct chats again, telling their members, without
// putting it in the default channel.
func Test_WorkspaceAddedBotHandler(t *testing.T) {
	ws, bot, peer := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)

	var added broker.MessageHandler
	m.broker.On("RegisterHandler", mock.Anything, broker.ChannelNormal, messages.TypeWorkspaceAddedBot, mock.Anything).
		Run(func(args mock.Arguments) { added, _ = args.Get(3).(broker.MessageHandler) }).Return(nil).Once()
	m.broker.On("RegisterHandler", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()
	m.broker.On("UnregisterHandler", mock.Anything, broker.ChannelNormal, messages.TypeWorkspaceAddedBot).
		Return().Once()
	m.broker.On("UnregisterHandler", mock.Anything, mock.Anything, mock.Anything).Return().Maybe()
	m.realtime.On("HandleClientFrames", realtime.FrameTyping, mock.Anything).Return().Once()
	m.realtime.On("RemoveClientFrames", realtime.FrameTyping).Return().Maybe()
	m.realtime.On("SetWatchChecker", mock.Anything).Return().Maybe()
	m.settings.On("GetInt64", mock.Anything, mock.Anything, mock.Anything).Return(int64(12), assert.AnError).Maybe()
	m.write.ExpectBegin().WillReturnError(assert.AnError).Maybe()
	require.NoError(t, i.Start())
	t.Cleanup(i.Stop)

	// The broker's transaction, apart from the connection of the jobs.
	conn, err := pgxmock.NewPool()
	require.NoError(t, err)
	c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindDirect,
		visibility: repository.ChatVisibilityClosed, state: repository.ChatStateOpen}
	conn.ExpectBegin()
	expectWorkspaceMember(conn, ws, bot, true)
	conn.ExpectQuery("-- name: ReopenUserDirectChats").WithArgs(ws, bot).
		WillReturnRows(conn.NewRows(chatColumns).AddRow(c.values()...))
	conn.ExpectQuery("-- name: SelectChatMemberIDs").WithArgs(ws, c.id).
		WillReturnRows(conn.NewRows([]string{"user"}).AddRow(bot).AddRow(peer))
	conn.ExpectQuery("-- name: NextChatSeq").WithArgs(ws, c.id).
		WillReturnRows(conn.NewRows([]string{"last_seq"}).AddRow(int64(5)))
	conn.ExpectQuery("-- name: InsertChatEvent").
		WithArgs(ws, c.id, int64(5), chats.EventChatUpdated, pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnRows(conn.NewRows([]string{"workspace", "id", "chat", "seq", "type", "data", "recipients", "created_at"}).
			AddRow(ws, types.NewIDV7Random(), c.id, int64(5), chats.EventChatUpdated, []byte("{}"),
				[]types.IDV7(nil), time.Now()))
	m.broker.On("Publish", mock.Anything, broker.ChannelChat, mock.MatchedBy(func(msg *messages.ChatEvent) bool {
		return msg.ChatID == c.id && msg.EventType == chats.EventChatUpdated
	}), mock.Anything, mock.Anything).Return(types.NewIDV7Random(), nil).Once()

	tx, err := conn.Begin(t.Context())
	require.NoError(t, err)
	env, err := messages.NewEnvelope(
		broker.ChannelNormal.String(),
		messages.NewWorkspaceAddedBot(ws, bot),
		types.NullIDV7{},
	)
	require.NoError(t, err)
	require.NoError(t, added(t.Context(), tx, env))
	require.NoError(t, conn.ExpectationsWereMet())
}
