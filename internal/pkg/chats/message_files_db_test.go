package chats_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// Test_EditMessage_Files_SQL edits the files of messages on real SQL.
func Test_EditMessage_Files_SQL(t *testing.T) {
	testhelpers.RealDBTx(t) // skips without a database
	const maxFiles = 3

	// fixture gives the bot's direct chat with Ada, a storage, and the last
	// update told to the chat.
	type fixture struct {
		*botDirect

		m       *mocks
		storage types.IDV7
		live    *chats.Message
	}
	setup := func(t *testing.T) *fixture {
		t.Helper()
		d, m := newBotDirectMocks(t)
		f := &fixture{botDirect: d, m: m, storage: types.NewIDV7Random()}
		m.workspaceSettings.On("Int", mock.Anything, f.ws, chats.WorkspaceMessageMaxFiles).
			Return(int64(maxFiles), nil).Maybe()
		f.exec(`INSERT INTO storages (id, name, type) VALUES ($1, $2, 'local')`, f.storage, f.storage.String())
		d.onEvent = func(msg *messages.ChatEvent) {
			if msg.EventType != chats.EventMessageUpdated {
				return
			}
			f.live = new(chats.Message)
			require.NoError(t, json.Unmarshal(msg.Data, f.live))
		}
		return f
	}
	add := func(f *fixture, chat, uploader types.IDV7, name, status string) types.IDV7 {
		f.t.Helper()
		id := types.NewIDV7Random()
		f.exec(`INSERT INTO files (id, workspace, storage, uploader, name, mime_type, declared_bytes, size_bytes, path,
			chat, status, uploaded_at) VALUES ($1, $2, $3, $4, $5, 'text/plain', 5, 5, 'p', $6, $7, NOW())`,
			id, f.ws, f.storage, uploader, name, chat, status)
		return id
	}
	file := func(f *fixture, name string) types.IDV7 { return add(f, f.withAda, f.bot, name, "ready") }
	send := func(f *fixture, body string, files ...types.IDV7) types.IDV7 {
		f.t.Helper()
		id := types.NewIDV7Random()
		_, err := f.Send(f.t.Context(), f.ws, f.withAda, chats.SendParams{
			ID: id, Body: body, Files: files, Actor: chats.Actor{User: f.bot, Bot: true},
		})
		require.NoError(f.t, err)
		return id
	}
	edit := func(f *fixture, id types.IDV7, p chats.EditParams) (chats.Message, error) {
		return f.EditMessage(f.t.Context(), f.ws, f.withAda, id, p, chats.Actor{User: f.bot, Bot: true})
	}
	names := func(files []chats.Attachment) []string {
		out := make([]string, 0, len(files))
		for _, a := range files {
			out = append(out, a.Name)
		}
		return out
	}

	t.Run("added, reordered, replaced and removed, told live and kept by the history", func(t *testing.T) {
		f := setup(t)
		a, b, c := file(f, "a"), file(f, "b"), file(f, "c")
		id := send(f, "hi", a)
		for _, step := range []struct {
			files []types.IDV7
			want  []string
		}{
			{[]types.IDV7{a, b}, []string{"a", "b"}},
			{[]types.IDV7{b, a, b}, []string{"b", "a"}},
			{[]types.IDV7{c}, []string{"c"}},
			// Those taken out may come back, to this message.
			{[]types.IDV7{a, c}, []string{"a", "c"}},
			{[]types.IDV7{}, []string{}},
		} {
			f.live = nil
			msg, err := edit(f, id, chats.EditParams{Files: step.files})
			require.NoError(t, err)
			assert.Equal(t, step.want, names(msg.Files))
			assert.Equal(t, "hi", msg.Body)
			require.NotNil(t, f.live, "the chat is told")
			assert.Equal(t, step.want, names(f.live.Files))
		}
		h, err := f.MessageEdits(t.Context(), f.ws, f.withAda, id, chats.Actor{User: f.bot, Bot: true})
		require.NoError(t, err)
		require.Len(t, h.Edits, 5)
		for j, want := range [][]string{{"a"}, {"a", "b"}, {"b", "a"}, {"c"}, {"a", "c"}} {
			assert.Equal(t, want, names(h.Edits[j].Files))
		}
		assert.Empty(t, h.Message.Files)
	})

	t.Run("a new text keeps them, and the live event has them", func(t *testing.T) {
		f := setup(t)
		id := send(f, "hi", file(f, "a"))
		_, err := edit(f, id, chats.EditParams{Body: new("ho")})
		require.NoError(t, err)
		require.NotNil(t, f.live)
		assert.Equal(t, []string{"a"}, names(f.live.Files))
	})

	t.Run("the same files change nothing", func(t *testing.T) {
		f := setup(t)
		a := file(f, "a")
		id := send(f, "hi", a)
		msg, err := edit(f, id, chats.EditParams{Files: []types.IDV7{a}})
		require.NoError(t, err)
		assert.Nil(t, f.live)
		assert.Nil(t, msg.EditedAt)
		assert.Equal(t, []string{"a"}, names(msg.Files))
	})

	t.Run("a message keeps text or files", func(t *testing.T) {
		f := setup(t)
		id := send(f, "", file(f, "a"))
		_, err := edit(f, id, chats.EditParams{Files: []types.IDV7{}})
		require.ErrorIs(t, err, chats.ErrEmptyMessage)
		msg, err := edit(f, id, chats.EditParams{Files: []types.IDV7{}, Body: new("text")})
		require.NoError(t, err)
		assert.Empty(t, msg.Files)
	})

	t.Run("the files it may not have are refused, by name", func(t *testing.T) {
		f := setup(t)
		kept := file(f, "kept")
		id := send(f, "hi", kept)
		elsewhere := file(f, "elsewhere")
		send(f, "other", elsewhere)
		removed := file(f, "removed")
		other := send(f, "third", removed)
		_, err := edit(f, other, chats.EditParams{Files: []types.IDV7{}})
		require.NoError(t, err)
		for name, bad := range map[string]types.IDV7{
			"another chat":               add(f, f.withBob, f.bot, "x", "ready"),
			"another uploader":           add(f, f.withAda, f.ada, "x", "ready"),
			"not uploaded yet":           add(f, f.withAda, f.bot, "x", "pending"),
			"in another message":         elsewhere,
			"taken out of another one":   removed,
			"none with this identifier":  types.NewIDV7Random(),
			"not of the chat's, no chat": workspaceFile(f.botDirect, f.storage),
		} {
			_, err = edit(f, id, chats.EditParams{Files: []types.IDV7{kept, bad}})
			var invalid *chats.InvalidFilesError
			require.ErrorAs(t, err, &invalid, name)
			require.ErrorIs(t, err, chats.ErrInvalidFile, name)
			assert.Equal(t, []types.IDV7{bad}, invalid.Files, name)
		}
	})

	t.Run("the limit is told, and a message over a lowered one may still lose files", func(t *testing.T) {
		f := setup(t)
		files := []types.IDV7{file(f, "1"), file(f, "2"), file(f, "3"), file(f, "4"), file(f, "5")}
		id := send(f, "hi", files[:3]...)
		_, err := edit(f, id, chats.EditParams{Files: files[:4]})
		var tooMany *chats.TooManyFilesError
		require.ErrorAs(t, err, &tooMany)
		require.ErrorIs(t, err, chats.ErrTooManyFiles)
		assert.Equal(t, int64(maxFiles), tooMany.Max)
		for pos, extra := range files[3:] {
			f.exec(`UPDATE files SET chat_message = $1 WHERE id = $2`, id, extra)
			f.exec(`INSERT INTO chats_messages_files (workspace, message, file, position) VALUES ($1, $2, $3, $4)`,
				f.ws, id, extra, pos+3)
		}
		msg, err := edit(f, id, chats.EditParams{Files: files[:4]})
		require.NoError(t, err)
		assert.Len(t, msg.Files, 4)
	})

	t.Run("the file of a voice message stays", func(t *testing.T) {
		f := setup(t)
		a := file(f, "a")
		id := send(f, "hi", a)
		f.exec(`UPDATE chats_messages SET payload = '{"voice":{"duration_ms":1000}}' WHERE id = $1`, id)
		_, err := edit(f, id, chats.EditParams{Files: []types.IDV7{}})
		require.ErrorIs(t, err, chats.ErrFilesFixed)
	})

	t.Run("sent again, a message comes back with its files", func(t *testing.T) {
		f := setup(t)
		a := file(f, "a")
		p := chats.SendParams{
			ID:    types.NewIDV7Random(),
			Files: []types.IDV7{a},
			Actor: chats.Actor{User: f.bot, Bot: true},
		}
		for range 2 {
			msg, err := f.Send(t.Context(), f.ws, f.withAda, p)
			require.NoError(t, err)
			assert.Equal(t, []string{"a"}, names(msg.Files))
		}
	})

	t.Run("a file taken out is read by its uploader and by who reads the history", func(t *testing.T) {
		f := setup(t)
		a := file(f, "a")
		id := send(f, "hi", a)
		access := func(user types.IDV7, admin, removed bool) error {
			return f.CheckFileAccess(t.Context(), chats.ChatFile{
				Workspace: f.ws, Chat: f.withAda, Message: &id, Uploader: &f.bot, Removed: removed,
			}, chats.Actor{User: user, WorkspaceAdmin: admin})
		}
		require.NoError(t, access(f.ada, false, false))
		_, err := edit(f, id, chats.EditParams{Files: []types.IDV7{}})
		require.NoError(t, err)
		var removed bool
		require.NoError(t, f.db.Write().GetConn().QueryRow(t.Context(),
			`SELECT removed_at IS NOT NULL FROM files WHERE id = $1`, a).Scan(&removed))
		require.True(t, removed)
		require.ErrorIs(t, access(f.ada, false, true), chats.ErrNoSuchFile)
		require.ErrorIs(t, access(f.bob, false, true), chats.ErrNoSuchFile)
		require.NoError(t, access(f.bot, false, true))
		f.m.adminLogs.On("Create", mock.Anything, mock.MatchedBy(func(p adminlogs.CreateParams) bool {
			return p.Metadata["action"] == "download_removed_file"
		}), mock.Anything).Return(&adminlogs.AdminLog{}, nil).Once()
		require.NoError(t, access(f.bob, true, true))
	})
}

// workspaceFile is a file of the bot's in the workspace, of no chat.
func workspaceFile(f *botDirect, storage types.IDV7) types.IDV7 {
	f.t.Helper()
	id := types.NewIDV7Random()
	f.exec(`INSERT INTO files (id, workspace, storage, uploader, name, mime_type, declared_bytes, size_bytes, path,
		status, uploaded_at) VALUES ($1, $2, $3, $4, 'w', 'text/plain', 5, 5, 'p', 'ready', NOW())`,
		id, f.ws, storage, f.bot)
	return id
}
