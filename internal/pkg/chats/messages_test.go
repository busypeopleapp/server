package chats_test

import (
	"encoding/binary"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

// idAt builds a UUIDv7 whose timestamp is `at`.
func idAt(t *testing.T, at time.Time) types.IDV7 {
	t.Helper()
	u := uuid.Must(uuid.NewV7())
	var ts [8]byte
	binary.BigEndian.PutUint64(ts[:], uint64(at.UnixMilli()))
	copy(u[:6], ts[2:])
	id, err := types.NewIDV7FromUUID(u)
	require.NoError(t, err)
	return id
}

func anyArgs(n int) []any {
	out := make([]any, n)
	for j := range out {
		out[j] = pgxmock.AnyArg()
	}
	return out
}

// expectNoQuota expects the quota check of a workspace without quota.
func expectNoQuota(t *testing.T, m *mocks, ws types.IDV7) {
	t.Helper()
	w := wsMocks.NewWorkspace(t)
	w.On("Plan").Return(types.NullIDV7{}).Once()
	m.workspaces.On("Get", mock.Anything, ws).Return(w, nil).Once()
}

// expectReactions expects the reactions, attachments and pins of a page
// of messages (no polls), none.
func expectReactions(conn pgxmock.PgxConnIface, ws types.IDV7) {
	conn.ExpectQuery("-- name: SelectChatReactions").WithArgs(ws, pgxmock.AnyArg()).
		WillReturnRows(conn.NewRows([]string{"message", "emoji", "users"}))
	expectAttachments(conn, ws)
	conn.ExpectQuery("-- name: SelectChatPinnedAmong").WithArgs(ws, pgxmock.AnyArg()).
		WillReturnRows(conn.NewRows([]string{"message"}))
}

func expectAttachments(conn pgxmock.PgxConnIface, ws types.IDV7) {
	conn.ExpectQuery("-- name: SelectChatMessagesFiles").WithArgs(ws, pgxmock.AnyArg()).
		WillReturnRows(conn.NewRows([]string{"message", "id", "name", "mime_type", "size_bytes", "width", "height"}))
}

func expectMaxLength(m *mocks, ws types.IDV7, maxLength int64) {
	m.workspaceSettings.On("Int", mock.Anything, ws, chats.WorkspaceMessageMaxLength).Return(maxLength, nil).Once()
}

// expectMessageEvent expects a message event: its change log entry and its
// publication, with or without a seq taken before.
func expectMessageEvent(m *mocks, c testChat, seq int64, eventType string, takeSeq bool) {
	if takeSeq {
		m.write.ExpectQuery("-- name: NextChatSeq").WithArgs(c.ws, c.id).
			WillReturnRows(m.write.NewRows([]string{"last_seq"}).AddRow(seq))
	}
	m.write.ExpectQuery("-- name: InsertChatEvent").
		WithArgs(c.ws, c.id, seq, eventType, pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnRows(m.write.NewRows([]string{"workspace", "id", "chat", "seq", "type", "data", "recipients", "created_at"}).
			AddRow(c.ws, types.NewIDV7Random(), c.id, seq, eventType, []byte("{}"), []types.IDV7(nil), time.Now()))
	m.broker.On("Publish", mock.Anything, broker.ChannelChat, mock.MatchedBy(func(msg messages.Message) bool {
		e, ok := msg.(*messages.ChatEvent)
		return ok && e.EventType == eventType && e.Seq == seq
	}), mock.Anything, mock.Anything).Return(types.NewIDV7Random(), nil).Once()
}

func TestInstance_Send(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	channel := func() testChat {
		return testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindChannel,
			visibility: repository.ChatVisibilityPublic, name: "general"}
	}

	t.Run("an id generated too long ago is refused", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.Send(t.Context(), ws, types.NewIDV7Random(), chats.SendParams{
			ID: idAt(t, time.Now().Add(-10*time.Minute)), Body: "hi", Actor: chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrInvalidMessageID)
	})

	t.Run("an id from the future is refused", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.Send(t.Context(), ws, types.NewIDV7Random(), chats.SendParams{
			ID: idAt(t, time.Now().Add(10*time.Minute)), Body: "hi", Actor: chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrInvalidMessageID)
	})

	t.Run("a blank message is refused", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.Send(t.Context(), ws, types.NewIDV7Random(), chats.SendParams{
			ID: types.NewIDV7Random(), Body: " \n\t ", Actor: chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrEmptyMessage)
	})

	t.Run("a message longer than the workspace allows is refused", func(t *testing.T) {
		i, m := getInstance(t)
		expectMaxLength(m, ws, 3)
		_, err := i.Send(t.Context(), ws, types.NewIDV7Random(), chats.SendParams{
			ID: types.NewIDV7Random(), Body: "héllo", Actor: chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrMessageTooLong)
	})

	t.Run("only members post", func(t *testing.T) {
		i, m := getInstance(t)
		c := channel()
		expectMaxLength(m, ws, 4000)
		m.write.ExpectBegin()
		expectLock(m, c, me, "")
		m.write.ExpectRollback()
		_, err := i.Send(t.Context(), ws, c.id, chats.SendParams{
			ID: types.NewIDV7Random(), Body: "hi", Actor: chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrNotMember)
	})

	t.Run("an archived chat is read-only", func(t *testing.T) {
		i, m := getInstance(t)
		c := channel()
		c.state = repository.ChatStateArchived
		expectMaxLength(m, ws, 4000)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectRollback()
		_, err := i.Send(t.Context(), ws, c.id, chats.SendParams{
			ID: types.NewIDV7Random(), Body: "hi", Actor: chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrReadOnly)
	})

	t.Run("a member posts, mentioning members only", func(t *testing.T) {
		i, m := getInstance(t)
		c := channel()
		id, stranger := types.NewIDV7Random(), types.NewIDV7Random()
		body := "hi <@" + other.String() + "> and <@" + stranger.String() + ">, @here"
		expectMaxLength(m, ws, 4000)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).WillReturnError(errNoRows)
		expectNoQuota(t, m, ws)
		m.write.ExpectQuery("-- name: SelectChatMembersAmong").
			WithArgs(ws, c.id, []types.IDV7{other, stranger}).
			WillReturnRows(m.write.NewRows([]string{"user"}).AddRow(other))
		m.write.ExpectQuery("-- name: NextChatSeq").WithArgs(ws, c.id).
			WillReturnRows(m.write.NewRows([]string{"last_seq"}).AddRow(int64(9)))
		m.write.ExpectQuery("-- name: InsertChatMessage :one").
			WithArgs(ws, id, c.id, int64(9), types.NewNullIDV7FromIDV7(&me), repository.ChatMessageKindText,
				pgxmock.AnyArg(),
				[]types.IDV7{
					other,
				}, false, true, pgxmock.AnyArg(), types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 9, author: &me, body: body}.rows(m.write))
		m.write.ExpectExec("-- name: TouchChatLastMessage").WithArgs(ws, c.id).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectQuery("-- name: UpdateChatMemberRead").WithArgs(int64(9), ws, c.id, me).
			WillReturnRows(m.write.NewRows([]string{"last_read_seq"}).AddRow(int64(9)))
		expectMessageEvent(m, c, 9, chats.EventMessageCreated, false)
		m.write.ExpectCommit()
		expectFlush(m, 1)

		msg, err := i.Send(
			t.Context(),
			ws,
			c.id,
			chats.SendParams{ID: id, Body: body + "\n\n", Actor: chats.Actor{User: me}},
		)
		require.NoError(t, err)
		assert.Equal(t, id, msg.ID)
		assert.Equal(t, int64(9), msg.Seq)
	})

	t.Run("a message sent with an AI app carries the app", func(t *testing.T) {
		i, m := getInstance(t)
		c := channel()
		id, app := types.NewIDV7Random(), types.NewIDV7Random()
		mark := viaapp.Mark{App: &app, Name: "Claude", LogoURI: new("https://api.example.com/oauth/clients/x/logo?v=1")}
		ctx := viaapp.WithMark(t.Context(), mark)
		expectMaxLength(m, ws, 4000)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).WillReturnError(errNoRows)
		expectNoQuota(t, m, ws)
		m.write.ExpectQuery("-- name: NextChatSeq").WithArgs(ws, c.id).
			WillReturnRows(m.write.NewRows([]string{"last_seq"}).AddRow(int64(9)))
		m.write.ExpectQuery("-- name: InsertChatMessage :one").
			WithArgs(ws, id, c.id, int64(9), types.NewNullIDV7FromIDV7(&me), repository.ChatMessageKindText,
				pgxmock.AnyArg(), pgxmock.AnyArg(), false, false, pgxmock.AnyArg(), types.NullIDV7{}, types.NullIDV7{},
				types.NewNullIDV7FromIDV7(&app), db.FromString("Claude")).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 9, author: &me, body: "hi"}.rows(m.write))
		m.write.ExpectExec("-- name: TouchChatLastMessage").WithArgs(ws, c.id).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectQuery("-- name: UpdateChatMemberRead").WithArgs(int64(9), ws, c.id, me).
			WillReturnRows(m.write.NewRows([]string{"last_read_seq"}).AddRow(int64(9)))
		expectMessageEvent(m, c, 9, chats.EventMessageCreated, false)
		m.write.ExpectCommit()
		expectFlush(m, 1)

		msg, err := i.Send(ctx, ws, c.id, chats.SendParams{ID: id, Body: "hi", Actor: chats.Actor{User: me}})
		require.NoError(t, err)
		// The live event is built from the message: it carries the logo of
		// the context's mark.
		assert.Equal(t, &mark, msg.ViaApp)
	})

	t.Run("sending the same message again returns it", func(t *testing.T) {
		i, m := getInstance(t)
		c := channel()
		id := types.NewIDV7Random()
		expectMaxLength(m, ws, 4000)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 4, author: &me, body: "hi"}.rows(m.write))
		file := types.NewIDV7Random()
		m.write.ExpectQuery("-- name: SelectChatMessagesFiles").WithArgs(ws, []types.IDV7{id}).
			WillReturnRows(m.write.NewRows([]string{"message", "id", "name", "mime_type", "size_bytes", "width", "height"}).
				AddRow(id, file, "a.pdf", "application/pdf", int64(3), db.FromInt4PTR[int32](nil), db.FromInt4PTR[int32](nil)),
			)
		m.write.ExpectRollback()

		msg, err := i.Send(t.Context(), ws, c.id, chats.SendParams{ID: id, Body: "hi", Actor: chats.Actor{User: me}})
		require.NoError(t, err)
		assert.Equal(t, int64(4), msg.Seq)
		require.Len(t, msg.Files, 1)
		assert.Equal(t, file, msg.Files[0].ID)
	})

	t.Run("an id used by someone else is refused", func(t *testing.T) {
		i, m := getInstance(t)
		c := channel()
		id := types.NewIDV7Random()
		expectMaxLength(m, ws, 4000)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 4, author: &other, body: "hi"}.rows(m.write))
		m.write.ExpectRollback()

		_, err := i.Send(t.Context(), ws, c.id, chats.SendParams{ID: id, Body: "hi", Actor: chats.Actor{User: me}})
		require.ErrorIs(t, err, chats.ErrMessageIDUsed)
	})

	t.Run("a thread reply cannot start a thread", func(t *testing.T) {
		i, m := getInstance(t)
		c := channel()
		id, reply, root := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		expectMaxLength(m, ws, 4000)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).WillReturnError(errNoRows)
		expectNoQuota(t, m, ws)
		m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, reply).
			WillReturnRows(testMessage{ws: ws, id: reply, chat: c.id, seq: 4, author: &other, body: "x",
				threadRoot: &root}.rows(m.write))
		m.write.ExpectRollback()

		_, err := i.Send(t.Context(), ws, c.id, chats.SendParams{
			ID: id, Body: "hi", ThreadRoot: &reply, Actor: chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrInvalidThread)
	})

	t.Run("a reply counts in its thread, followed by its author and the root's", func(t *testing.T) {
		i, m := getInstance(t)
		c := channel()
		id, root := types.NewIDV7Random(), types.NewIDV7Random()
		expectMaxLength(m, ws, 4000)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).WillReturnError(errNoRows)
		expectNoQuota(t, m, ws)
		m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, root).
			WillReturnRows(testMessage{ws: ws, id: root, chat: c.id, seq: 2, author: &other, body: "q"}.rows(m.write))
		m.write.ExpectQuery("-- name: NextChatSeq").WithArgs(ws, c.id).
			WillReturnRows(m.write.NewRows([]string{"last_seq"}).AddRow(int64(10)))
		m.write.ExpectQuery("-- name: InsertChatMessage :one").WithArgs(anyArgs(15)...).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 10, author: &me, body: "a",
				threadRoot: &root}.rows(m.write))
		m.write.ExpectExec("-- name: TouchChatLastMessage").WithArgs(ws, c.id).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectExec("-- name: AddChatThreadReply").WithArgs(ws, root).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectQuery("-- name: SelectChatMembersAmong").WithArgs(ws, c.id, []types.IDV7{me, other}).
			WillReturnRows(m.write.NewRows([]string{"user"}).AddRow(me).AddRow(other))
		m.write.ExpectExec("-- name: InsertChatThreadFollowers").WithArgs(ws, c.id, root, []types.IDV7{me, other}).
			WillReturnResult(pgxmock.NewResult("INSERT", 2))
		m.write.ExpectQuery("-- name: UpdateChatThreadRead").WithArgs(int64(10), ws, c.id, root, me).
			WillReturnRows(m.write.NewRows([]string{"last_read_seq"}).AddRow(int64(10)))
		expectMessageEvent(m, c, 10, chats.EventMessageCreated, false)
		m.write.ExpectCommit()
		expectFlush(m, 1)

		sent := testhelpers.WatchMetric(
			t,
			"bp_chats_messages_sent_total",
			labelKind,
			"text",
			"chat_kind",
			string(c.kind),
		)
		msg, err := i.Send(t.Context(), ws, c.id, chats.SendParams{
			ID: id, Body: "a", ThreadRoot: &root, Actor: chats.Actor{User: me},
		})
		require.NoError(t, err)
		sent(1)
		assert.Equal(t, &root, msg.ThreadRoot)
	})
}

func TestInstance_EditMessage(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindGroup,
		visibility: repository.ChatVisibilityClosed}

	t.Run("only the author edits", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		expectMaxLength(m, ws, 4000)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessageForUpdate").WithArgs(ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 3, author: &other, body: "x"}.rows(m.write))
		m.write.ExpectRollback()

		_, err := i.EditMessage(
			t.Context(),
			ws,
			c.id,
			id,
			chats.EditParams{Body: new("y")},
			chats.Actor{User: me, WorkspaceAdmin: true},
		)
		require.ErrorIs(t, err, chats.ErrForbidden)
	})

	t.Run("a deleted message cannot be edited", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		expectMaxLength(m, ws, 4000)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessageForUpdate").WithArgs(ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 3, author: &me, body: "x",
				deleted: true}.rows(m.write))
		m.write.ExpectRollback()

		_, err := i.EditMessage(t.Context(), ws, c.id, id, chats.EditParams{Body: new("y")}, chats.Actor{User: me})
		require.ErrorIs(t, err, chats.ErrMessageDeleted)
	})

	t.Run("a message of another chat does not exist here", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		expectMaxLength(m, ws, 4000)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessageForUpdate").WithArgs(ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: types.NewIDV7Random(), seq: 3, author: &me,
				body: "x"}.rows(m.write))
		m.write.ExpectRollback()

		_, err := i.EditMessage(t.Context(), ws, c.id, id, chats.EditParams{Body: new("y")}, chats.Actor{User: me})
		require.ErrorIs(t, err, chats.ErrNoSuchMessage)
	})

	t.Run("the author edits, keeping the previous version", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		expectMaxLength(m, ws, 4000)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessageForUpdate").WithArgs(ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 3, author: &me, body: "x"}.rows(m.write))
		expectAttachments(m.write, ws)
		m.write.ExpectExec("-- name: InsertChatMessageEdit").
			WithArgs(ws, id, pgxmock.AnyArg(), []types.IDV7{}, []byte(nil), []byte("[]"), types.NewNullIDV7FromIDV7(&me)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectQuery("-- name: UpdateChatMessageBody").
			WithArgs("y", []types.IDV7{}, false, false, []byte(nil), ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 3, author: &me, body: "y"}.rows(m.write))
		expectAttachments(m.write, ws)
		expectMessageEvent(m, c, 11, chats.EventMessageUpdated, true)
		m.write.ExpectCommit()
		expectFlush(m, 1)

		edited := testhelpers.WatchMetric(t, "bp_chats_messages_edited_total")
		msg, err := i.EditMessage(t.Context(), ws, c.id, id, chats.EditParams{Body: new("y")}, chats.Actor{User: me})
		require.NoError(t, err)
		edited(1)
		assert.Equal(t, "y", msg.Body)
	})
}

func TestInstance_DeleteMessage(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	channel := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindChannel,
		visibility: repository.ChatVisibilityPublic, name: "general"}

	t.Run("a member cannot delete someone else's message", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		m.write.ExpectBegin()
		expectLock(m, channel, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessageForUpdate").WithArgs(ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: channel.id, seq: 3, author: &other, body: "x"}.rows(m.write))
		m.write.ExpectRollback()

		require.ErrorIs(t, i.DeleteMessage(t.Context(), ws, channel.id, id, chats.Actor{User: me}), chats.ErrForbidden)
	})

	t.Run("a workspace admin deletes any message, recorded in the admin log", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		m.write.ExpectBegin()
		expectLock(m, channel, me, "")
		m.write.ExpectQuery("-- name: SelectChatMessageForUpdate").WithArgs(ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: channel.id, seq: 3, author: &other, body: "x"}.rows(m.write))
		m.write.ExpectQuery("-- name: MarkChatMessageDeleted").WithArgs(types.NewNullIDV7FromIDV7(&me), ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: channel.id, seq: 3, author: &other, body: "x",
				deleted: true}.rows(m.write))
		m.write.ExpectExec("-- name: DeleteChatMessageReactions").WithArgs(ws, id).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		m.write.ExpectExec("-- name: DeleteChatPin").WithArgs(ws, channel.id, id).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		form := []any{ws, types.NewIDV7Random(), other, repository.ChatFormStateCanceled, int32(1)}
		m.write.ExpectQuery("-- name: CancelChatFormsOfMessage").WithArgs(ws, id).
			WillReturnRows(m.write.NewRows(formChangeColumns).AddRow(form...))
		m.realtime.EXPECT().Relay(mock.Anything, ws, []types.IDV7{other}, mock.Anything).Return(nil).Once()
		expectMessageEvent(m, channel, 12, chats.EventMessageDeleted, true)
		m.adminLogs.On("Create", mock.Anything, mock.MatchedBy(func(p adminlogs.CreateParams) bool {
			return p.Action == repository.AdminLogActionDelete && p.Metadata["message"] == id.String()
		}), mock.Anything).Return(&adminlogs.AdminLog{}, nil).Once()
		m.write.ExpectCommit()
		expectFlush(m, 1)

		deleted := testhelpers.WatchMetric(t, "bp_chats_messages_deleted_total")
		require.NoError(
			t,
			i.DeleteMessage(t.Context(), ws, channel.id, id, chats.Actor{User: me, WorkspaceAdmin: true}),
		)
		deleted(1)
	})

	t.Run("deleting a deleted message does nothing", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		m.write.ExpectBegin()
		expectLock(m, channel, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessageForUpdate").WithArgs(ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: channel.id, seq: 3, author: &me, body: "x",
				deleted: true}.rows(m.write))
		m.write.ExpectRollback()

		require.NoError(t, i.DeleteMessage(t.Context(), ws, channel.id, id, chats.Actor{User: me}))
	})
}

func TestInstance_Messages(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindChannel,
		visibility: repository.ChatVisibilityPublic, name: "general"}

	t.Run("a public channel is read without joining", func(t *testing.T) {
		i, m := getInstance(t)
		expectGet(m, c, me, "", 3)
		expectBanned(m, c, me, false)
		m.read.ExpectQuery("-- name: SelectChatTimelineBefore").
			WithArgs(ws, c.id, int64(1<<63-1), int32(chats.DefaultMessagesPage)).
			WillReturnRows(m.read.NewRows(messageColumns).
				AddRow(testMessage{ws: ws, chat: c.id, seq: 7, author: &other, body: "first"}.values()...))
		expectReactions(m.read, ws)

		list, err := i.Messages(t.Context(), ws, c.id, chats.Actor{User: me}, chats.MessagesParams{})
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, "first", list[0].Body)
	})

	t.Run("the threads the reader follows tell their unread replies", func(t *testing.T) {
		i, m := getInstance(t)
		followed, other2 := types.NewIDV7Random(), types.NewIDV7Random()
		expectGet(m, c, me, repository.ChatMemberRoleMember, 3)
		m.read.ExpectQuery("-- name: SelectChatTimelineBefore").
			WithArgs(ws, c.id, int64(1<<63-1), int32(chats.DefaultMessagesPage)).
			WillReturnRows(m.read.NewRows(messageColumns).
				AddRow(testMessage{ws: ws, id: followed, chat: c.id, seq: 7, author: &other, body: "a", replies: 3}.values()...).
				AddRow(testMessage{ws: ws, id: other2, chat: c.id, seq: 8, author: &other, body: "b", replies: 1}.values()...).
				AddRow(testMessage{ws: ws, chat: c.id, seq: 9, author: &other, body: "no thread"}.values()...))
		expectReactions(m.read, ws)
		m.read.ExpectQuery("-- name: SelectChatThreadsUnread").
			WithArgs(ws, me, pgxmock.AnyArg()).
			WillReturnRows(m.read.NewRows([]string{"root", "unread"}).AddRow(followed, int32(2)))

		list, err := i.Messages(t.Context(), ws, c.id, chats.Actor{User: me}, chats.MessagesParams{})
		require.NoError(t, err)
		require.Len(t, list, 3)
		unread := map[string]int32{}
		for _, msg := range list {
			unread[msg.Body] = msg.UnreadReplies
		}
		assert.Equal(t, map[string]int32{"a": 2, "b": 0, "no thread": 0}, unread,
			"b is a thread the reader does not follow")
	})

	t.Run("not by those banned from it", func(t *testing.T) {
		i, m := getInstance(t)
		expectGet(m, c, me, "", 3)
		expectBanned(m, c, me, true)
		_, err := i.Messages(t.Context(), ws, c.id, chats.Actor{User: me}, chats.MessagesParams{})
		require.ErrorIs(t, err, chats.ErrBanned)
	})

	t.Run("a thread of a public channel is read without joining, not by those banned from it", func(t *testing.T) {
		i, m := getInstance(t)
		root := types.NewIDV7Random()
		expectGet(m, c, me, "", 3)
		expectBanned(m, c, me, false)
		m.read.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, root).
			WillReturnRows(testMessage{ws: ws, id: root, chat: c.id, seq: 4, author: &other, body: "root"}.rows(m.read))
		m.read.ExpectQuery("-- name: SelectChatThreadReplies").
			WithArgs(ws, root, int64(0), int32(chats.DefaultMessagesPage)).
			WillReturnRows(m.read.NewRows(messageColumns).
				AddRow(testMessage{ws: ws, chat: c.id, seq: 5, author: &other, body: "reply", threadRoot: &root}.values()...),
			)
		expectReactions(m.read, ws)

		got, replies, err := i.Thread(t.Context(), ws, c.id, root, chats.Actor{User: me}, 0, 0)
		require.NoError(t, err)
		assert.Equal(t, "root", got.Body)
		require.Len(t, replies, 1)
		assert.Equal(t, "reply", replies[0].Body)

		expectGet(m, c, me, "", 3)
		expectBanned(m, c, me, true)
		_, _, err = i.Thread(t.Context(), ws, c.id, root, chats.Actor{User: me}, 0, 0)
		require.ErrorIs(t, err, chats.ErrBanned)
	})

	t.Run("a closed channel is not read without joining, even by workspace admins", func(t *testing.T) {
		i, m := getInstance(t)
		closed := c
		closed.visibility = repository.ChatVisibilityClosed
		expectGet(m, closed, me, "", 3)
		_, err := i.Messages(t.Context(), ws, c.id, chats.Actor{User: me, WorkspaceAdmin: true}, chats.MessagesParams{})
		require.ErrorIs(t, err, chats.ErrNotMember)
	})

	t.Run("the latest messages come oldest first, deleted ones as tombstones", func(t *testing.T) {
		i, m := getInstance(t)
		expectGet(m, c, me, repository.ChatMemberRoleMember, 3)
		m.read.ExpectQuery("-- name: SelectChatTimelineBefore").
			WithArgs(ws, c.id, int64(1<<63-1), int32(chats.DefaultMessagesPage)).
			WillReturnRows(m.read.NewRows(messageColumns).
				AddRow(testMessage{ws: ws, chat: c.id, seq: 8, author: &other, body: "gone", deleted: true}.values()...).
				AddRow(testMessage{ws: ws, chat: c.id, seq: 7, author: &other, body: "first"}.values()...))
		expectReactions(m.read, ws)

		list, err := i.Messages(t.Context(), ws, c.id, chats.Actor{User: me}, chats.MessagesParams{})
		require.NoError(t, err)
		require.Len(t, list, 2)
		assert.Equal(t, int64(7), list[0].Seq)
		assert.Equal(t, "first", list[0].Body)
		assert.Empty(t, list[1].Body)
		assert.NotNil(t, list[1].DeletedAt)
	})

	t.Run("around a message: half before, the rest from it on", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		expectGet(m, c, me, repository.ChatMemberRoleMember, 3)
		m.read.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 20, author: &other, body: "x"}.rows(m.read))
		m.read.ExpectQuery("-- name: SelectChatTimelineBefore").WithArgs(ws, c.id, int64(20), int32(5)).
			WillReturnRows(m.read.NewRows(messageColumns).
				AddRow(testMessage{ws: ws, chat: c.id, seq: 19, author: &other, body: "b"}.values()...))
		m.read.ExpectQuery("-- name: SelectChatTimelineAfter").WithArgs(ws, c.id, int64(19), int32(9)).
			WillReturnRows(m.read.NewRows(messageColumns).
				AddRow(testMessage{ws: ws, id: id, chat: c.id, seq: 20, author: &other, body: "x"}.values()...))
		expectReactions(m.read, ws)

		list, err := i.Messages(
			t.Context(),
			ws,
			c.id,
			chats.Actor{User: me},
			chats.MessagesParams{Around: &id, Limit: 10},
		)
		require.NoError(t, err)
		require.Len(t, list, 2)
		assert.Equal(t, int64(19), list[0].Seq)
		assert.Equal(t, id, list[1].ID)
	})
}

func TestInstance_MessageEdits(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindChannel,
		visibility: repository.ChatVisibilityPublic, name: "general"}
	editColumns := []string{
		"workspace",
		"message",
		"version",
		"body",
		"mentions",
		"ciphertext",
		"edited_by",
		"edited_at",
		"epoch",
		"mls_generation",
		"payload",
		"files",
	}

	t.Run("the author cannot read their deleted message", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectChat :one").WithArgs(ws, c.id).WillReturnRows(c.countRows(m.write, 2))
		expectMembership(m.write, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 3, author: &me, body: "x",
				deleted: true}.rows(m.write))
		m.write.ExpectRollback()

		_, err := i.MessageEdits(t.Context(), ws, c.id, id, chats.Actor{User: me})
		require.ErrorIs(t, err, chats.ErrForbidden)
	})

	t.Run("a workspace admin reads a deleted message, recorded in the admin log", func(t *testing.T) {
		i, m := getInstance(t)
		id, gone := types.NewIDV7Random(), types.NewIDV7Random()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectChat :one").WithArgs(ws, c.id).WillReturnRows(c.countRows(m.write, 2))
		expectMembership(m.write, c, me, "")
		m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 3, author: &other, body: "last",
				deleted: true}.rows(m.write))
		m.write.ExpectQuery("-- name: SelectChatMessageEdits").WithArgs(ws, id).
			WillReturnRows(m.write.NewRows(editColumns).
				AddRow(ws, id, int32(1), db.FromString("first"), []types.IDV7{}, []byte(nil),
					types.NewNullIDV7FromIDV7(&other),
					time.Now(), pgtype.Int8{}, pgtype.Int8{}, []byte(`{"actions":[]}`),
					[]byte(`[{"id":"`+gone.String()+`","name":"a.pdf","mime_type":"application/pdf","size":3}]`)).
				AddRow(ws, id, int32(2), pgtype.Text{}, []types.IDV7{}, []byte("sealed"),
					types.NewNullIDV7FromIDV7(&other), time.Now(), db.FromInt8(4), db.FromInt8(1), []byte(nil),
					[]byte(nil)))
		expectAttachments(m.write, ws)
		m.adminLogs.On("Create", mock.Anything, mock.MatchedBy(func(p adminlogs.CreateParams) bool {
			return p.Action == repository.AdminLogActionRead && p.Metadata["action"] == "read_message_history"
		}), mock.Anything).Return(&adminlogs.AdminLog{}, nil).Once()
		m.write.ExpectCommit()

		h, err := i.MessageEdits(t.Context(), ws, c.id, id, chats.Actor{User: me, WorkspaceAdmin: true})
		require.NoError(t, err)
		assert.Equal(t, "last", h.Message.Body)
		require.Len(t, h.Edits, 2)
		assert.JSONEq(t, `{"actions":[]}`, string(h.Edits[0].Payload), "a version keeps its actions")
		assert.Equal(t, []chats.Attachment{{ID: gone, Name: "a.pdf", MimeType: "application/pdf", Size: 3}},
			h.Edits[0].Files, "and its files, even deleted since")
		assert.Nil(t, h.Edits[1].Files)
		assert.Nil(t, h.Edits[0].Epoch)
		assert.Nil(t, h.Edits[0].Generation)
		// An encrypted version comes with the epoch and generation whose
		// keys open it.
		assert.Equal(t, []byte("sealed"), h.Edits[1].Ciphertext)
		assert.Equal(t, new(int64(4)), h.Edits[1].Epoch)
		assert.Equal(t, new(int64(1)), h.Edits[1].Generation)
	})
}
