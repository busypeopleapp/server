package customemoji_test

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/customemoji"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/pkg/types"
)

func TestValidShortcode(t *testing.T) {
	for _, ok := range []string{"ok", "party_parrot", "thumbs-up-2", "abcdefghijabcdefghijabcdefghij12"} {
		assert.True(t, customemoji.ValidShortcode(ok), ok)
	}
	for _, bad := range []string{"", "a", ":party:", "Party", "party parrot", "fête", "abcdefghijabcdefghijabcdefghij123"} {
		assert.False(t, customemoji.ValidShortcode(bad), bad)
	}
}

func TestStandardShortcode(t *testing.T) {
	for _, std := range []string{"smile", "-1", "100", "thumbsup", "zzz"} {
		assert.True(t, customemoji.StandardShortcode(std), std)
	}
	for _, custom := range []string{"party_parrot", "", "#", "smile_", ":smile:"} {
		assert.False(t, customemoji.StandardShortcode(custom), custom)
	}
}

func TestInstance_List(t *testing.T) {
	i, m := getInstance(t)
	ws, file, creator := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	row := &repository.WorkspacesEmoji{
		ID: types.NewIDV7Random(), Workspace: ws, Shortcode: "party",
		File: types.NewNullIDV7FromIDV7(&file), CreatedBy: types.NewNullIDV7FromIDV7(&creator), CreatedAt: testNow,
	}
	m.read.ExpectQuery("-- name: SelectWorkspaceEmojis").WithArgs(ws).WillReturnRows(emojiRows(row))

	got, err := i.List(t.Context(), ws)

	require.NoError(t, err)
	assert.Equal(t, []customemoji.Emoji{{
		ID: row.ID, Shortcode: "party", File: file, CreatedBy: row.CreatedBy, CreatedAt: testNow,
	}}, got)
}

func TestInstance_Add(t *testing.T) {
	ws, actor := types.NewIDV7Random(), types.NewIDV7Random()
	body := func() io.Reader { return bytes.NewReader([]byte("image")) }

	t.Run("refuses an invalid shortcode", func(t *testing.T) {
		i, _ := getInstance(t)

		_, err := i.Add(t.Context(), ws, actor, "Not OK", body())

		require.ErrorIs(t, err, customemoji.ErrInvalidShortcode)
	})

	t.Run("refuses a standard shortcode", func(t *testing.T) {
		i, _ := getInstance(t)

		_, err := i.Add(t.Context(), ws, actor, "smile", body())

		require.ErrorIs(t, err, customemoji.ErrStandardShortcode)
	})

	t.Run("refuses a member while only admins add emoji", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaces.On("IsAdmin", mock.Anything, ws, actor).Return(false, nil).Once()
		m.settings.On("Bool", mock.Anything, ws, customemoji.MembersManage).Return(false, nil).Once()

		_, err := i.Add(t.Context(), ws, actor, "party", body())

		require.ErrorIs(t, err, customemoji.ErrNotAllowed)
	})

	t.Run("refuses a shortcode taken, by an emoji or a deleted one, before storing the image", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaces.On("IsAdmin", mock.Anything, ws, actor).Return(true, nil).Once()
		m.read.ExpectQuery("-- name: SelectWorkspaceEmojiByShortcode").WithArgs(ws, "party").
			WillReturnRows(emojiRows(&repository.WorkspacesEmoji{
				ID: types.NewIDV7Random(), Workspace: ws, Shortcode: "party", CreatedAt: testNow,
				DeletedAt: testDeletedAt(),
			}))

		_, err := i.Add(t.Context(), ws, actor, "party", body())

		require.ErrorIs(t, err, customemoji.ErrShortcodeTaken)
	})

	t.Run("passes on a refused image", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaces.On("IsAdmin", mock.Anything, ws, actor).Return(true, nil).Once()
		m.read.ExpectQuery("-- name: SelectWorkspaceEmojiByShortcode").WithArgs(ws, "party").
			WillReturnError(pgx.ErrNoRows)
		m.files.On("CreateEmoji", mock.Anything, ws, actor, mock.Anything).
			Return(nil, &files.PictureError{Problem: files.PictureAnimated}).Once()

		_, err := i.Add(t.Context(), ws, actor, "party", body())

		require.ErrorIs(t, err, files.ErrInvalidPicture)
	})

	t.Run("a member adds one while the workspace lets them, and the sockets learn it", func(t *testing.T) {
		i, m := getInstance(t)
		file := types.NewIDV7Random()
		m.workspaces.On("IsAdmin", mock.Anything, ws, actor).Return(false, nil).Once()
		m.settings.On("Bool", mock.Anything, ws, customemoji.MembersManage).Return(true, nil).Once()
		m.read.ExpectQuery("-- name: SelectWorkspaceEmojiByShortcode").WithArgs(ws, "party").
			WillReturnError(pgx.ErrNoRows)
		m.files.On("CreateEmoji", mock.Anything, ws, actor, mock.Anything).
			Return(files.FromDB(&repository.File{ID: file, Workspace: ws, Emoji: true}), nil).Once()
		row := &repository.WorkspacesEmoji{
			ID: types.NewIDV7Random(), Workspace: ws, Shortcode: "party",
			File: types.NewNullIDV7FromIDV7(&file), CreatedBy: types.NewNullIDV7FromIDV7(&actor), CreatedAt: testNow,
		}
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertWorkspaceEmoji").
			WithArgs(ws, "party", file, types.NewNullIDV7FromIDV7(&actor)).
			WillReturnRows(emojiRows(row))
		m.broker.On("Publish", mock.Anything, broker.ChannelChat, &messages.WorkspaceEmojiChanged{
			WorkspaceID: ws, Action: customemoji.ActionAdded, Shortcode: "party",
			File: row.File, CreatedBy: row.CreatedBy, CreatedAt: testNow,
		}, mock.Anything, mock.Anything).Return(types.NewIDV7Random(), nil).Once()
		m.write.ExpectCommit()

		got, err := i.Add(t.Context(), ws, actor, "party", body())

		require.NoError(t, err)
		assert.Equal(t, customemoji.Emoji{
			ID: row.ID, Shortcode: "party", File: file, CreatedBy: row.CreatedBy, CreatedAt: testNow,
		}, got)
	})

	t.Run("a shortcode taken meanwhile deletes the stored image", func(t *testing.T) {
		i, m := getInstance(t)
		file := types.NewIDV7Random()
		m.workspaces.On("IsAdmin", mock.Anything, ws, actor).Return(true, nil).Once()
		m.read.ExpectQuery("-- name: SelectWorkspaceEmojiByShortcode").WithArgs(ws, "party").
			WillReturnError(pgx.ErrNoRows)
		m.files.On("CreateEmoji", mock.Anything, ws, actor, mock.Anything).
			Return(files.FromDB(&repository.File{ID: file, Workspace: ws, Emoji: true}), nil).Once()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertWorkspaceEmoji").
			WithArgs(ws, "party", file, types.NewNullIDV7FromIDV7(&actor)).
			WillReturnRows(emojiRows())
		m.write.ExpectRollback()
		m.files.On("DeleteFiles", mock.Anything, file).Once()

		_, err := i.Add(t.Context(), ws, actor, "party", body())

		require.ErrorIs(t, err, customemoji.ErrShortcodeTaken)
	})
}

func TestInstance_Delete(t *testing.T) {
	ws, admin, member := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	emojiOf := func(creator types.IDV7, file types.IDV7) *repository.WorkspacesEmoji {
		return &repository.WorkspacesEmoji{
			ID: types.NewIDV7Random(), Workspace: ws, Shortcode: "party",
			File: types.NewNullIDV7FromIDV7(&file), CreatedBy: types.NewNullIDV7FromIDV7(&creator), CreatedAt: testNow,
		}
	}

	t.Run("refuses an invalid shortcode", func(t *testing.T) {
		i, _ := getInstance(t)

		require.ErrorIs(t, i.Delete(t.Context(), ws, admin, ":party:"), customemoji.ErrInvalidShortcode)
	})

	t.Run("no such emoji, or a deleted one", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectWorkspaceEmojiForUpdate").WithArgs(ws, "party").
			WillReturnError(pgx.ErrNoRows)
		m.write.ExpectRollback()

		require.ErrorIs(t, i.Delete(t.Context(), ws, admin, "party"), customemoji.ErrNoSuchEmoji)
	})

	t.Run("a member cannot delete someone else's", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectWorkspaceEmojiForUpdate").WithArgs(ws, "party").
			WillReturnRows(emojiRows(emojiOf(admin, types.NewIDV7Random())))
		m.workspaces.On("IsAdmin", mock.Anything, ws, member, mock.Anything).Return(false, nil).Once()
		m.write.ExpectRollback()

		require.ErrorIs(t, i.Delete(t.Context(), ws, member, "party"), customemoji.ErrNotAllowed)
	})

	t.Run("a member cannot delete their own once members no longer manage emoji", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectWorkspaceEmojiForUpdate").WithArgs(ws, "party").
			WillReturnRows(emojiRows(emojiOf(member, types.NewIDV7Random())))
		m.workspaces.On("IsAdmin", mock.Anything, ws, member, mock.Anything).Return(false, nil).Once()
		m.settings.On("Bool", mock.Anything, ws, customemoji.MembersManage).Return(false, nil).Once()
		m.write.ExpectRollback()

		require.ErrorIs(t, i.Delete(t.Context(), ws, member, "party"), customemoji.ErrNotAllowed)
	})

	t.Run("a member deletes their own: no notification", func(t *testing.T) {
		i, m := getInstance(t)
		file := types.NewIDV7Random()
		row := emojiOf(member, file)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectWorkspaceEmojiForUpdate").WithArgs(ws, "party").
			WillReturnRows(emojiRows(row))
		m.workspaces.On("IsAdmin", mock.Anything, ws, member, mock.Anything).Return(false, nil).Once()
		m.settings.On("Bool", mock.Anything, ws, customemoji.MembersManage).Return(true, nil).Once()
		m.write.ExpectExec("-- name: MarkWorkspaceEmojiDeleted").
			WithArgs(types.NewNullIDV7FromIDV7(&member), row.ID).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		expectReactionsRemoved(m, ws)
		expectDeletedPublished(m, ws)
		m.write.ExpectCommit()
		m.files.On("DeleteFiles", mock.Anything, file).Once()

		require.NoError(t, i.Delete(t.Context(), ws, member, "party"))
	})

	t.Run("an admin deletes anyone's, and its creator is notified", func(t *testing.T) {
		i, m := getInstance(t)
		file := types.NewIDV7Random()
		row := emojiOf(member, file)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectWorkspaceEmojiForUpdate").WithArgs(ws, "party").
			WillReturnRows(emojiRows(row))
		m.workspaces.On("IsAdmin", mock.Anything, ws, admin, mock.Anything).Return(true, nil).Once()
		m.write.ExpectExec("-- name: MarkWorkspaceEmojiDeleted").
			WithArgs(types.NewNullIDV7FromIDV7(&admin), row.ID).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		expectReactionsRemoved(m, ws)
		m.notifications.On("Notify", mock.Anything, mock.Anything, mock.MatchedBy(func(p notifications.NotifyParams) bool {
			return p.Workspace == ws && p.Kind == customemoji.NotificationDeleted &&
				len(p.Users) == 1 && p.Users[0] == member && p.Actor != nil && *p.Actor == admin &&
				string(p.Data) == `{"shortcode":"party"}`
		})).
			Return([]types.IDV7{member}, nil).
			Once()
		expectDeletedPublished(m, ws)
		m.write.ExpectCommit()
		m.files.On("DeleteFiles", mock.Anything, file).Once()

		require.NoError(t, i.Delete(t.Context(), ws, admin, "party"))
	})

	t.Run("nothing is deleted when its reactions cannot be removed", func(t *testing.T) {
		i, m := getInstance(t)
		row := emojiOf(admin, types.NewIDV7Random())
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectWorkspaceEmojiForUpdate").WithArgs(ws, "party").
			WillReturnRows(emojiRows(row))
		m.workspaces.On("IsAdmin", mock.Anything, ws, admin, mock.Anything).Return(true, nil).Once()
		m.write.ExpectExec("-- name: MarkWorkspaceEmojiDeleted").
			WithArgs(types.NewNullIDV7FromIDV7(&admin), row.ID).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.chats.On("RemoveEmojiReactions", mock.Anything, mock.Anything, ws, ":party:").
			Return(errors.New("boom")).Once()
		m.write.ExpectRollback()

		require.Error(t, i.Delete(t.Context(), ws, admin, "party"))
	})
}

// expectReactionsRemoved expects the reactions with :party: removed from
// chat messages and comments.
func expectReactionsRemoved(m *mocks, ws types.IDV7) {
	m.chats.On("RemoveEmojiReactions", mock.Anything, mock.Anything, ws, ":party:").Return(nil).Once()
	m.comments.On("RemoveEmojiReactions", mock.Anything, mock.Anything, ws, ":party:").Return(nil).Once()
}

// expectDeletedPublished expects the deletion of :party: told to the
// workspace's sockets.
func expectDeletedPublished(m *mocks, ws types.IDV7) {
	m.broker.On("Publish", mock.Anything, broker.ChannelChat, &messages.WorkspaceEmojiChanged{
		WorkspaceID: ws, Action: customemoji.ActionDeleted, Shortcode: "party",
	}, mock.Anything, mock.Anything).Return(types.NewIDV7Random(), nil).Once()
}
