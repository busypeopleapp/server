package chats_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

func TestInstance_AddReaction(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindGroup,
		visibility: repository.ChatVisibilityClosed}

	t.Run("only one emoji is a reaction", func(t *testing.T) {
		i, _ := getInstance(t)
		for _, e := range []string{"", "a", "👍👍 ok", ":+1:", "\u200d👍", "1", "👍x"} {
			err := i.AddReaction(t.Context(), ws, c.id, types.NewIDV7Random(), e, chats.Actor{User: me})
			require.ErrorIs(t, err, chats.ErrInvalidEmoji, "%q", e)
		}
	})

	t.Run("emoji sequences are reactions", func(t *testing.T) {
		for _, e := range []string{"👍", "👍🏽", "❤\ufe0f", "🇫🇷", "1\ufe0f\u20e3", "👨\u200d👩\u200d👧", "🏴\U000E0067\U000E0062\U000E0073\U000E0063\U000E0074\U000E007F", "™\ufe0f"} {
			i, m := getInstance(t)
			id := types.NewIDV7Random()
			m.write.ExpectBegin()
			expectLock(m, c, me, repository.ChatMemberRoleMember)
			m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).
				WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 2, author: &other, body: "x"}.rows(m.write))
			m.write.ExpectQuery("-- name: SelectChatMessageEmojis").WithArgs(e, ws, id).
				WillReturnRows(m.write.NewRows([]string{"emojis", "present"}).AddRow(int64(1), true))
			m.write.ExpectExec("-- name: InsertChatReaction").WithArgs(ws, id, me, e).
				WillReturnResult(pgxmock.NewResult("INSERT", 0))
			m.write.ExpectRollback()
			require.NoError(t, i.AddReaction(t.Context(), ws, c.id, id, e, chats.Actor{User: me}), "%q", e)
		}
	})

	t.Run("a 51st distinct emoji is refused", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 2, author: &other, body: "x"}.rows(m.write))
		m.write.ExpectQuery("-- name: SelectChatMessageEmojis").WithArgs("🎉", ws, id).
			WillReturnRows(m.write.NewRows([]string{"emojis", "present"}).AddRow(int64(50), false))
		m.write.ExpectRollback()
		require.ErrorIs(
			t,
			i.AddReaction(t.Context(), ws, c.id, id, "🎉", chats.Actor{User: me}),
			chats.ErrTooManyReactions,
		)
	})

	t.Run("a deleted message takes no reaction", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 2, author: &other, body: "x",
				deleted: true}.rows(m.write))
		m.write.ExpectRollback()
		require.ErrorIs(
			t,
			i.AddReaction(t.Context(), ws, c.id, id, "🎉", chats.Actor{User: me}),
			chats.ErrMessageDeleted,
		)
	})

	t.Run("a new reaction is a change of the chat", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 2, author: &other, body: "x"}.rows(m.write))
		m.write.ExpectQuery("-- name: SelectChatMessageEmojis").WithArgs("🎉", ws, id).
			WillReturnRows(m.write.NewRows([]string{"emojis", "present"}).AddRow(int64(0), false))
		m.write.ExpectExec("-- name: InsertChatReaction").WithArgs(ws, id, me, "🎉").
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		expectMessageEvent(m, c, 5, chats.EventReactionAdded, true)
		m.write.ExpectCommit()
		expectFlush(m, 1)
		reacted := testhelpers.WatchMetric(t, "bp_chats_messages_reactions_total", "action", "added")
		require.NoError(t, i.AddReaction(t.Context(), ws, c.id, id, "🎉", chats.Actor{User: me}))
		reacted(1)
	})

	t.Run("a live custom emoji is a reaction, locked before the chat", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: ShareLiveWorkspaceEmoji").WithArgs(ws, "party").
			WillReturnRows(m.write.NewRows([]string{"id"}).AddRow(types.NewIDV7Random()))
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 2, author: &other, body: "x"}.rows(m.write))
		m.write.ExpectQuery("-- name: SelectChatMessageEmojis").WithArgs(":party:", ws, id).
			WillReturnRows(m.write.NewRows([]string{"emojis", "present"}).AddRow(int64(0), false))
		m.write.ExpectExec("-- name: InsertChatReaction").WithArgs(ws, id, me, ":party:").
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		expectMessageEvent(m, c, 5, chats.EventReactionAdded, true)
		m.write.ExpectCommit()
		expectFlush(m, 1)
		require.NoError(t, i.AddReaction(t.Context(), ws, c.id, id, ":party:", chats.Actor{User: me}))
	})

	t.Run("an unknown or deleted custom emoji is refused", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: ShareLiveWorkspaceEmoji").WithArgs(ws, "gone").WillReturnError(errNoRows)
		m.write.ExpectRollback()
		require.ErrorIs(t, i.AddReaction(t.Context(), ws, c.id, types.NewIDV7Random(), ":gone:", chats.Actor{User: me}),
			chats.ErrInvalidEmoji)
	})

	t.Run("only members react", func(t *testing.T) {
		i, m := getInstance(t)
		pub := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindChannel,
			visibility: repository.ChatVisibilityPublic, name: "general"}
		m.write.ExpectBegin()
		expectLock(m, pub, me, "")
		m.write.ExpectRollback()
		require.ErrorIs(t, i.AddReaction(t.Context(), ws, pub.id, types.NewIDV7Random(), "🎉", chats.Actor{User: me}),
			chats.ErrNotMember)
	})
}

func TestInstance_RemoveReaction(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindGroup,
		visibility: repository.ChatVisibilityClosed}
	i, m := getInstance(t)
	id := types.NewIDV7Random()
	m.write.ExpectBegin()
	expectLock(m, c, me, repository.ChatMemberRoleMember)
	m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).
		WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 2, author: &me, body: "x"}.rows(m.write))
	m.write.ExpectExec("-- name: DeleteChatReaction").WithArgs(ws, id, me, "🎉").
		WillReturnResult(pgxmock.NewResult("DELETE", 1))
	expectMessageEvent(m, c, 6, chats.EventReactionRemoved, true)
	m.write.ExpectCommit()
	expectFlush(m, 1)
	removed := testhelpers.WatchMetric(t, "bp_chats_messages_reactions_total", "action", "removed")
	require.NoError(t, i.RemoveReaction(t.Context(), ws, c.id, id, "🎉", chats.Actor{User: me}))
	removed(1)

	t.Run("a deleted custom emoji has nothing left to remove", func(t *testing.T) {
		gi, gm := getInstance(t)
		gm.write.ExpectBegin()
		gm.write.ExpectQuery("-- name: ShareLiveWorkspaceEmoji").WithArgs(ws, "gone").WillReturnError(errNoRows)
		gm.write.ExpectRollback()
		require.NoError(t, gi.RemoveReaction(t.Context(), ws, c.id, id, ":gone:", chats.Actor{User: me}))
	})
}

func TestInstance_RemoveEmojiReactions(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindGroup,
		visibility: repository.ChatVisibilityClosed}
	i, m := getInstance(t)
	m.write.ExpectBegin()
	tx, err := m.write.Begin(t.Context())
	require.NoError(t, err)
	root := types.NewIDV7Random()
	m.write.ExpectQuery("-- name: DeleteWorkspaceChatEmojiReactions").WithArgs(ws, ":party:").
		WillReturnRows(m.write.NewRows([]string{"chat", "message", "user_id", "thread_root", "message_deleted"}).
			AddRow(c.id, types.NewIDV7Random(), me, types.NullIDV7{}, false).
			AddRow(c.id, types.NewIDV7Random(), other, types.NewNullIDV7FromIDV7(&root), false).
			AddRow(c.id, types.NewIDV7Random(), other, types.NullIDV7{}, true))
	expectMessageEvent(m, c, 7, chats.EventReactionRemoved, true)
	expectMessageEvent(m, c, 8, chats.EventReactionRemoved, true)
	removed := testhelpers.WatchMetric(t, "bp_chats_messages_reactions_total", "action", "removed")

	require.NoError(t, i.RemoveEmojiReactions(t.Context(), tx, ws, ":party:"))
	removed(3)
}

func TestInstance_MarkRead(t *testing.T) {
	ws, chat, me := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("moves the position and tells the reader's other devices", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectQuery("-- name: UpdateChatMemberRead").WithArgs(int64(40), ws, chat, me).
			WillReturnRows(m.write.NewRows([]string{"last_read_seq"}).AddRow(int64(31)))
		m.realtime.On("Relay", mock.Anything, ws, []types.IDV7{me}, mock.MatchedBy(func(f realtime.Frame) bool {
			var e chats.Event
			return f.Type == realtime.FrameChatEvent && *f.Chat == chat && f.Seq == nil &&
				json.Unmarshal(f.Data, &e) == nil && e.Type == chats.EventMemberRead &&
				string(e.Data) == `{"seq":31}`
		})).Return(nil).Once()

		pos, err := i.MarkRead(t.Context(), ws, chat, 40, chats.Actor{User: me})
		require.NoError(t, err)
		assert.Equal(t, int64(31), pos)
	})

	t.Run("a non-member has no read position", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectQuery("-- name: UpdateChatMemberRead").WithArgs(int64(4), ws, chat, me).WillReturnError(errNoRows)
		_, err := i.MarkRead(t.Context(), ws, chat, 4, chats.Actor{User: me})
		require.ErrorIs(t, err, chats.ErrNotMember)
	})

	t.Run("a thread not followed has no read position", func(t *testing.T) {
		i, m := getInstance(t)
		root := types.NewIDV7Random()
		m.write.ExpectQuery("-- name: UpdateChatThreadRead").WithArgs(int64(4), ws, chat, root, me).
			WillReturnError(errNoRows)
		_, err := i.MarkThreadRead(t.Context(), ws, chat, root, 4, chats.Actor{User: me})
		require.ErrorIs(t, err, chats.ErrNotFollowing)
	})
}

func TestInstance_Sync(t *testing.T) {
	ws, me, chat := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	quiet, root := types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)
	m.workspaceSettings.On("Bool", mock.Anything, ws, chats.WorkspacePrivateEnabled).Return(true, nil)
	m.read.ExpectQuery("-- name: SelectChatsSync").WithArgs(ws, me, true).
		WillReturnRows(m.read.NewRows(
			[]string{"id", "last_seq", "last_read_seq", "unread", "mentions", "threads", "unread_thread", "devices"},
		).
			AddRow(chat, int64(50), int64(20), int32(100), int32(2), int32(1), types.NewNullIDV7FromIDV7(&root), "").
			AddRow(quiet, int64(9), int64(9), int32(0), int32(0), int32(0), types.NullIDV7{}, "4d65bc44"))

	list, err := i.Sync(t.Context(), ws, me)
	require.NoError(t, err)
	assert.Equal(
		t,
		[]chats.SyncEntry{
			{Chat: chat, LastSeq: 50, LastReadSeq: 20, Unread: 100, Mentions: 2, Threads: 1, UnreadThread: &root},
			{Chat: quiet, LastSeq: 9, LastReadSeq: 9, Devices: "4d65bc44"},
		},
		list,
	)
}

func TestInstance_Events(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindGroup,
		visibility: repository.ChatVisibilityClosed}
	eventColumns := []string{"workspace", "id", "chat", "seq", "type", "data", "recipients", "created_at"}
	expectChat := func(m *mocks, lastSeq int64) {
		values := c.values()
		values[12] = lastSeq
		m.read.ExpectQuery("-- name: SelectChat :one").WithArgs(ws, c.id).
			WillReturnRows(m.read.NewRows(chatCountColumns).AddRow(append(values, int64(3))...))
		expectMembership(m.read, c, me, repository.ChatMemberRoleMember)
	}

	t.Run("an up-to-date client gets nothing", func(t *testing.T) {
		i, m := getInstance(t)
		expectChat(m, 10)
		list, more, err := i.Events(t.Context(), ws, c.id, chats.Actor{User: me}, 10, 0)
		require.NoError(t, err)
		assert.Empty(t, list)
		assert.False(t, more)
	})

	t.Run("beyond the retention, the client reloads", func(t *testing.T) {
		i, m := getInstance(t)
		expectChat(m, 10)
		m.workspaceSettings.On("Int", mock.Anything, ws, chats.WorkspaceEventsRetentionMonths).
			Return(int64(3), nil).
			Once()
		m.read.ExpectQuery("-- name: SelectChatFirstEventSeq").WithArgs(ws, c.id, pgxmock.AnyArg()).
			WillReturnRows(m.read.NewRows([]string{"first_seq"}).AddRow(int64(6)))
		_, _, err := i.Events(t.Context(), ws, c.id, chats.Actor{User: me}, 4, 0)
		require.ErrorIs(t, err, chats.ErrEventsExpired)
	})

	t.Run("returns a page and tells more follow", func(t *testing.T) {
		i, m := getInstance(t)
		expectChat(m, 10)
		m.workspaceSettings.On("Int", mock.Anything, ws, chats.WorkspaceEventsRetentionMonths).
			Return(int64(3), nil).
			Once()
		m.read.ExpectQuery("-- name: SelectChatFirstEventSeq").WithArgs(ws, c.id, pgxmock.AnyArg()).
			WillReturnRows(m.read.NewRows([]string{"first_seq"}).AddRow(int64(5)))
		rows := m.read.NewRows(eventColumns)
		for seq := int64(5); seq <= 7; seq++ {
			rows.AddRow(
				ws,
				types.NewIDV7Random(),
				c.id,
				seq,
				chats.EventMessageCreated,
				[]byte(`{}`),
				[]types.IDV7(nil),
				time.Now(),
			)
		}
		m.read.ExpectQuery("-- name: SelectChatEventsAfter").
			WithArgs(ws, c.id, int64(4), pgxmock.AnyArg(), me, int32(3)).
			WillReturnRows(rows)

		list, more, err := i.Events(t.Context(), ws, c.id, chats.Actor{User: me}, 4, 2)
		require.NoError(t, err)
		require.Len(t, list, 2)
		assert.Equal(t, int64(5), list[0].Seq)
		assert.True(t, more)
	})
}

func TestInstance_Typing(t *testing.T) {
	ws, chat, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	start := func(t *testing.T) (*mocks, realtime.ClientFrameHandler) {
		t.Helper()
		i, m := getInstance(t)
		var typing realtime.ClientFrameHandler
		m.broker.On("RegisterHandler", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)
		m.broker.On("UnregisterHandler", mock.Anything, mock.Anything, mock.Anything).Return().Maybe()
		m.realtime.On("HandleClientFrames", realtime.FrameTyping, mock.Anything).
			Run(func(a mock.Arguments) { typing, _ = a.Get(1).(realtime.ClientFrameHandler) }).Return().Once()
		m.realtime.On("RemoveClientFrames", realtime.FrameTyping).Return().Maybe()
		m.realtime.On("SetWatchChecker", mock.Anything).Return().Maybe()
		m.realtime.On("Watchers", mock.Anything, mock.Anything).Return(nil).Maybe()
		m.settings.On("GetInt64", mock.Anything, mock.Anything, mock.Anything).Return(int64(12), assert.AnError).Maybe()
		m.write.ExpectBegin().WillReturnError(assert.AnError).Maybe()
		require.NoError(t, i.Start())
		t.Cleanup(i.Stop)
		require.NotNil(t, typing)
		return m, typing
	}
	members := func(m *mocks, users ...types.IDV7) {
		rows := m.read.NewRows([]string{"user"})
		for _, u := range users {
			rows.AddRow(u)
		}
		m.read.ExpectQuery("-- name: SelectChatMemberIDs").WithArgs(ws, chat).WillReturnRows(rows)
	}

	t.Run("relayed to the other members, at most every interval", func(t *testing.T) {
		m, typing := start(t)
		members(m, me, other)
		m.realtime.On("Relay", mock.Anything, ws, []types.IDV7{other}, mock.MatchedBy(func(f realtime.Frame) bool {
			return f.Type == realtime.FrameTyping && *f.Chat == chat &&
				string(f.Data) == `{"user":"`+me.String()+`"}`
		})).Return(nil).Once()

		typing(context.Background(), me, ws, realtime.Frame{Type: realtime.FrameTyping, Workspace: &ws, Chat: &chat})
		// Throttled: no second lookup nor relay.
		typing(context.Background(), me, ws, realtime.Frame{Type: realtime.FrameTyping, Workspace: &ws, Chat: &chat})
	})

	t.Run("a non-member's typing is dropped", func(t *testing.T) {
		m, typing := start(t)
		members(m, other)
		typing(context.Background(), me, ws, realtime.Frame{Type: realtime.FrameTyping, Workspace: &ws, Chat: &chat})
	})
}

func TestInstance_SendQuota(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindGroup,
		visibility: repository.ChatVisibilityClosed}
	i, m := getInstance(t)
	id, planID := types.NewIDV7Random(), types.NewIDV7Random()
	expectMaxLength(m, ws, 4000)
	m.write.ExpectBegin()
	expectLock(m, c, me, repository.ChatMemberRoleMember)
	m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).WillReturnError(errNoRows)
	w := wsMocks.NewWorkspace(t)
	w.On("Plan").Return(types.NewNullIDV7FromIDV7(&planID)).Once()
	m.workspaces.On("Get", mock.Anything, ws).Return(w, nil).Once()
	m.plans.On("Get", mock.Anything, planID).
		Return(plans.PlanFromDB(&repository.Plan{ID: planID, Messages: db.FromInt8(100)}), nil).Once()
	m.read.ExpectQuery("-- name: SumWorkspaceChatMessages").WithArgs(ws).
		WillReturnRows(m.read.NewRows([]string{"messages"}).AddRow(int64(100)))
	m.write.ExpectRollback()

	_, err := i.Send(t.Context(), ws, c.id, chats.SendParams{ID: id, Body: "hi", Actor: chats.Actor{User: me}})
	require.ErrorIs(t, err, chats.ErrQuota)
}
