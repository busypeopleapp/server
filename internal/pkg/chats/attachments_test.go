package chats_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

var attachColumns = []string{
	"id",
	"workspace",
	"chat",
	"chat_message",
	"removed_at",
	"uploader",
	"status",
	"mime_type",
	"size_bytes",
}

// attachRow is a file row as the attachment check reads it.
type attachRow struct {
	id, ws, chat types.IDV7
	uploader     types.IDV7
	message      *types.IDV7
	removed      bool
	status       repository.FileStatus
	mime         string
	size         int64
}

func (a attachRow) values() []any {
	status := a.status
	if status == "" {
		status = repository.FileStatusReady
	}
	var removed pgtype.Timestamptz
	if a.removed {
		removed = db.FromTime(time.Now())
	}
	return []any{a.id, a.ws, types.NewNullIDV7FromIDV7(&a.chat), types.NewNullIDV7FromIDV7(a.message), removed,
		types.NewNullIDV7FromIDV7(&a.uploader), status, a.mime, a.size}
}

func expectMaxFiles(m *mocks, ws types.IDV7, maxFiles int64) {
	m.workspaceSettings.On("Int", mock.Anything, ws, chats.WorkspaceMessageMaxFiles).Return(maxFiles, nil).Once()
}

func TestInstance_SendAttachments(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindGroup,
		visibility: repository.ChatVisibilityClosed}

	t.Run("more files than the workspace allows are refused", func(t *testing.T) {
		i, m := getInstance(t)
		expectMaxFiles(m, ws, 1)
		_, err := i.Send(t.Context(), ws, c.id, chats.SendParams{
			ID: types.NewIDV7Random(), Files: []types.IDV7{types.NewIDV7Random(), types.NewIDV7Random()},
			Actor: chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrTooManyFiles)
	})

	t.Run("a voice message is one audio file with bounded duration and waveform", func(t *testing.T) {
		i, _ := getInstance(t)
		f := types.NewIDV7Random()
		for _, p := range []chats.SendParams{
			{Files: []types.IDV7{f, types.NewIDV7Random()}, Voice: &chats.Voice{DurationMs: 1000}},
			{Files: []types.IDV7{f}, Voice: &chats.Voice{DurationMs: 0}},
			{Files: []types.IDV7{f}, Voice: &chats.Voice{DurationMs: chats.MaxVoiceDurationMs + 1}},
			{Files: []types.IDV7{f}, Voice: &chats.Voice{DurationMs: 1000, Waveform: []int{0, 256}}},
			{Voice: &chats.Voice{DurationMs: 1000}},
		} {
			p.ID, p.Actor = types.NewIDV7Random(), chats.Actor{User: me}
			_, err := i.Send(t.Context(), ws, c.id, p)
			require.ErrorIs(t, err, chats.ErrInvalidVoice)
		}
	})

	// expectSendUpTo expects a send of `id` up to the attachment check.
	expectSendUpTo := func(t *testing.T, m *mocks, id types.IDV7, rows ...attachRow) {
		t.Helper()
		// No body: the length limit is not read.
		expectMaxFiles(m, ws, 10)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).WillReturnError(errNoRows)
		expectNoQuota(t, m, ws)
		out := m.write.NewRows(attachColumns)
		for _, r := range rows {
			out.AddRow(r.values()...)
		}
		m.write.ExpectQuery("-- name: SelectChatFilesForAttach").WithArgs(pgxmock.AnyArg()).WillReturnRows(out)
	}

	t.Run("only ready, unattached files the sender registered for the chat are attached", func(t *testing.T) {
		f := types.NewIDV7Random()
		sent := types.NewIDV7Random()
		for name, r := range map[string]attachRow{
			"another chat":         {id: f, ws: ws, chat: types.NewIDV7Random(), uploader: me},
			"someone else's":       {id: f, ws: ws, chat: c.id, uploader: other},
			"already attached":     {id: f, ws: ws, chat: c.id, uploader: me, message: &sent},
			"still being uploaded": {id: f, ws: ws, chat: c.id, uploader: me, status: repository.FileStatusPending},
		} {
			i, m := getInstance(t)
			id := types.NewIDV7Random()
			expectSendUpTo(t, m, id, r)
			m.write.ExpectRollback()
			_, err := i.Send(t.Context(), ws, c.id, chats.SendParams{
				ID: id, Files: []types.IDV7{f}, Actor: chats.Actor{User: me},
			})
			require.ErrorIs(t, err, chats.ErrInvalidFile, name)
		}
	})

	t.Run("a voice message needs an audio file", func(t *testing.T) {
		i, m := getInstance(t)
		id, f := types.NewIDV7Random(), types.NewIDV7Random()
		expectSendUpTo(t, m, id, attachRow{id: f, ws: ws, chat: c.id, uploader: me, mime: "image/png"})
		m.write.ExpectRollback()
		_, err := i.Send(t.Context(), ws, c.id, chats.SendParams{
			ID: id, Files: []types.IDV7{f}, Voice: &chats.Voice{DurationMs: 1200}, Actor: chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrInvalidVoice)
	})

	t.Run("a voice message's file is bounded by its duration", func(t *testing.T) {
		i, m := getInstance(t)
		id, f := types.NewIDV7Random(), types.NewIDV7Random()
		expectSendUpTo(t, m, id, attachRow{id: f, ws: ws, chat: c.id, uploader: me, mime: "audio/ogg",
			size: chats.MaxVoiceSize(1200) + 1})
		m.write.ExpectRollback()
		_, err := i.Send(t.Context(), ws, c.id, chats.SendParams{
			ID: id, Files: []types.IDV7{f}, Voice: &chats.Voice{DurationMs: 1200}, Actor: chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrInvalidVoice)
	})

	t.Run("a voice message without text attaches its audio", func(t *testing.T) {
		i, m := getInstance(t)
		id, f := types.NewIDV7Random(), types.NewIDV7Random()
		expectSendUpTo(t, m, id, attachRow{id: f, ws: ws, chat: c.id, uploader: me, mime: "audio/ogg",
			size: chats.MaxVoiceSize(1200)})
		m.write.ExpectQuery("-- name: NextChatSeq").WithArgs(ws, c.id).
			WillReturnRows(m.write.NewRows([]string{"last_seq"}).AddRow(int64(3)))
		m.write.ExpectQuery("-- name: InsertChatMessage :one").
			WithArgs(ws, id, c.id, int64(3), types.NewNullIDV7FromIDV7(&me), repository.ChatMessageKindText,
				db.NullString(""), []types.IDV7{}, false, false,
				[]byte(
					`{"voice":{"duration_ms":1200,"waveform":[0,128,255]}}`,
				), types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 3, author: &me}.rows(m.write))
		m.write.ExpectExec("-- name: AttachChatFiles").WithArgs(id, ws, c.id, []types.IDV7{f}, me).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectExec("-- name: InsertChatMessageFiles").WithArgs(ws, id, []types.IDV7{f}).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectExec("-- name: TouchChatLastMessage").WithArgs(ws, c.id).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectQuery("-- name: UpdateChatMemberRead").WithArgs(int64(3), ws, c.id, me).
			WillReturnRows(m.write.NewRows([]string{"last_read_seq"}).AddRow(int64(3)))
		m.write.ExpectQuery("-- name: SelectChatMessagesFiles").WithArgs(ws, []types.IDV7{id}).
			WillReturnRows(m.write.NewRows([]string{"message", "id", "name", "mime_type", "size_bytes", "width", "height"}).
				AddRow(id, f, "voice.ogg", "audio/ogg", int64(4096), db.FromInt4PTR[int32](nil), db.FromInt4PTR[int32](nil)),
			)
		expectMessageEvent(m, c, 3, chats.EventMessageCreated, false)
		m.write.ExpectCommit()
		expectFlush(m, 1)

		sent := testhelpers.WatchMetric(
			t,
			"bp_chats_messages_sent_total",
			labelKind,
			"voice",
			"chat_kind",
			string(c.kind),
		)
		msg, err := i.Send(t.Context(), ws, c.id, chats.SendParams{
			ID: id, Files: []types.IDV7{f, f}, Voice: &chats.Voice{DurationMs: 1200, Waveform: []int{0, 128, 255}},
			Actor: chats.Actor{User: me},
		})
		require.NoError(t, err)
		sent(1)
		require.Len(t, msg.Files, 1)
		assert.Equal(t, "voice.ogg", msg.Files[0].Name)
	})

	t.Run("a file another message took meanwhile is refused", func(t *testing.T) {
		i, m := getInstance(t)
		id, f := types.NewIDV7Random(), types.NewIDV7Random()
		expectSendUpTo(t, m, id, attachRow{id: f, ws: ws, chat: c.id, uploader: me, mime: "image/png"})
		m.write.ExpectQuery("-- name: NextChatSeq").WithArgs(ws, c.id).
			WillReturnRows(m.write.NewRows([]string{"last_seq"}).AddRow(int64(3)))
		m.write.ExpectQuery("-- name: InsertChatMessage :one").WithArgs(anyArgs(15)...).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 3, author: &me}.rows(m.write))
		m.write.ExpectExec("-- name: AttachChatFiles").WithArgs(id, ws, c.id, []types.IDV7{f}, me).
			WillReturnResult(pgxmock.NewResult("UPDATE", 0))
		m.write.ExpectRollback()
		_, err := i.Send(
			t.Context(),
			ws,
			c.id,
			chats.SendParams{ID: id, Files: []types.IDV7{f}, Actor: chats.Actor{User: me}},
		)
		require.ErrorIs(t, err, chats.ErrInvalidFile)
	})
}

func TestInstance_CheckFileAccess(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindChannel,
		visibility: repository.ChatVisibilityPublic, name: "general"}

	t.Run("before it is sent, only its uploader reads it", func(t *testing.T) {
		i, _ := getInstance(t)
		f := chats.ChatFile{Workspace: ws, Chat: c.id, Uploader: &me}
		require.NoError(t, i.CheckFileAccess(t.Context(), f, chats.Actor{User: me}))
		require.ErrorIs(t, i.CheckFileAccess(t.Context(), f, chats.Actor{User: other, WorkspaceAdmin: true}),
			chats.ErrNoSuchFile)
	})

	expectFile := func(m *mocks, viewer types.IDV7, role repository.ChatMemberRole, msg types.IDV7, deleted bool) {
		expectGet(m, c, viewer, role, 2)
		m.read.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, msg).
			WillReturnRows(testMessage{ws: ws, id: msg, chat: c.id, seq: 2, author: &me, deleted: deleted}.rows(m.read))
	}

	t.Run("once sent, the readers of a public channel read it, not those banned from it", func(t *testing.T) {
		i, m := getInstance(t)
		msg := types.NewIDV7Random()
		f := chats.ChatFile{Workspace: ws, Chat: c.id, Message: &msg, Uploader: &me}
		expectFile(m, other, repository.ChatMemberRoleMember, msg, false)
		require.NoError(t, i.CheckFileAccess(t.Context(), f, chats.Actor{User: other}))
		expectFile(m, other, "", msg, false)
		expectBanned(m, c, other, false)
		require.NoError(t, i.CheckFileAccess(t.Context(), f, chats.Actor{User: other}))
		expectFile(m, other, "", msg, false)
		expectBanned(m, c, other, true)
		require.ErrorIs(t, i.CheckFileAccess(t.Context(), f, chats.Actor{User: other}), chats.ErrNoSuchFile)
	})

	t.Run("once its message is deleted, only workspace admins read it, recorded", func(t *testing.T) {
		i, m := getInstance(t)
		msg := types.NewIDV7Random()
		f := chats.ChatFile{Workspace: ws, Chat: c.id, Message: &msg, Uploader: &me}
		expectFile(m, me, repository.ChatMemberRoleMember, msg, true)
		require.ErrorIs(t, i.CheckFileAccess(t.Context(), f, chats.Actor{User: me}), chats.ErrNoSuchFile)

		expectFile(m, other, "", msg, true)
		m.write.ExpectBegin()
		m.adminLogs.On("Create", mock.Anything, mock.MatchedBy(func(p adminlogs.CreateParams) bool {
			return p.Action == repository.AdminLogActionRead && p.Metadata["action"] == "download_deleted_file"
		}), mock.Anything).Return(&adminlogs.AdminLog{}, nil).Once()
		m.write.ExpectCommit()
		require.NoError(t, i.CheckFileAccess(t.Context(), f, chats.Actor{User: other, WorkspaceAdmin: true}))
	})

	t.Run("a file of a deleted chat is nobody's", func(t *testing.T) {
		i, m := getInstance(t)
		msg := types.NewIDV7Random()
		m.read.ExpectQuery("-- name: SelectChat :one").WithArgs(ws, c.id).WillReturnError(errNoRows)
		err := i.CheckFileAccess(t.Context(), chats.ChatFile{Workspace: ws, Chat: c.id, Message: &msg},
			chats.Actor{User: me, WorkspaceAdmin: true})
		require.ErrorIs(t, err, chats.ErrNoSuchFile)
	})
}

func TestInstance_CheckUpload(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindChannel,
		visibility: repository.ChatVisibilityPublic, name: "general"}

	i, m := getInstance(t)
	expectGet(m, c, me, "", 2)
	require.ErrorIs(t, i.CheckUpload(t.Context(), ws, c.id, "image/png", chats.Actor{User: me}), chats.ErrNotMember)

	archived := c
	archived.state = repository.ChatStateArchived
	expectGet(m, archived, me, repository.ChatMemberRoleMember, 2)
	require.ErrorIs(t, i.CheckUpload(t.Context(), ws, c.id, "image/png", chats.Actor{User: me}), chats.ErrReadOnly)
}

func TestInstance_DeleteRemovesFiles(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindChannel,
		visibility: repository.ChatVisibilityPublic, name: "general"}
	i, m := getInstance(t)
	kept, gone := types.NewIDV7Random(), types.NewIDV7Random()

	m.write.ExpectBegin()
	expectLock(m, c, me, repository.ChatMemberRoleAdmin)
	m.write.ExpectQuery("-- name: SelectChatMemberIDs").WithArgs(ws, c.id).
		WillReturnRows(m.write.NewRows([]string{"user"}))
	m.write.ExpectQuery("-- name: SelectChatFileIDs").WithArgs(ws, c.id).
		WillReturnRows(m.write.NewRows([]string{"id"}).AddRow(kept).AddRow(gone))
	m.write.ExpectExec("-- name: DeleteChat").WithArgs(ws, c.id).WillReturnResult(pgxmock.NewResult("DELETE", 1))
	m.write.ExpectCommit()
	// A failure is left to the orphan sweep; an already deleted file is fine.
	m.files.On("Delete", mock.Anything, kept).Return(assert.AnError).Once()
	m.files.On("Delete", mock.Anything, gone).Return(files.ErrNoSuchFile).Once()

	require.NoError(t, i.Delete(t.Context(), ws, c.id, chats.Actor{User: me}))
}

func TestInstance_SweepOrphanFiles(t *testing.T) {
	i, m := getInstance(t)
	a, b := types.NewIDV7Random(), types.NewIDV7Random()
	m.read.ExpectQuery("-- name: SelectOrphanChatFiles").WithArgs(int32(500)).
		WillReturnRows(m.read.NewRows([]string{"id"}).AddRow(a).AddRow(b))
	m.files.On("Delete", mock.Anything, a).Return(nil).Once()
	m.files.On("Delete", mock.Anything, b).Return(assert.AnError).Once()

	n, err := i.SweepOrphanFiles(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 1, n)
}
