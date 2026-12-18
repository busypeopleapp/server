package chats_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

var (
	backgroundColumns = []string{
		"file",
		"owner",
		"shared",
		"created_at",
		"name",
		"mime_type",
		"size_bytes",
		"width",
		"height",
	}
	backgroundFileColumns = []string{"id", "workspace", "uploader", "status", "mime_type", "size_bytes", "background"}
)

type testBackground struct {
	ws, id, owner types.IDV7
	shared        bool
}

func (b testBackground) rows(conn pgxmock.PgxConnIface) *pgxmock.Rows {
	return conn.NewRows(backgroundColumns).AddRow(b.id, b.owner, b.shared, time.Now(), "beach.jpg", "image/jpeg",
		int64(2048), pgtype.Int4{Int32: 1920, Valid: true}, pgtype.Int4{Int32: 1080, Valid: true})
}

func expectBackgrounds(m *mocks, ws types.IDV7, enabled bool) {
	m.workspaceSettings.On("Bool", mock.Anything, ws, chats.WorkspaceCallCustomBackgrounds).Return(enabled, nil).Once()
}

func expectBackgroundCounts(m *mocks, ws, owner types.IDV7, owned, ownedShared, shared int64) {
	m.write.ExpectExec("-- name: LockCallBackgroundOwner").WithArgs(owner).
		WillReturnResult(pgxmock.NewResult("SELECT", 1))
	m.write.ExpectQuery("-- name: CountCallBackgrounds").WithArgs(owner, ws).
		WillReturnRows(m.write.NewRows([]string{"owned", "owned_shared", "shared"}).AddRow(owned, ownedShared, shared))
}

func TestInstance_Backgrounds(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("refused when the workspace does not allow them", func(t *testing.T) {
		i, m := getInstance(t)
		expectBackgrounds(m, ws, false)
		_, err := i.Backgrounds(t.Context(), ws, chats.Actor{User: me})
		require.ErrorIs(t, err, chats.ErrBackgroundsDisabled)

		expectBackgrounds(m, ws, false)
		require.ErrorIs(t, i.CheckBackgroundUpload(t.Context(), ws, "image/png", 10), chats.ErrBackgroundsDisabled)
	})

	t.Run("uploads are images of the allowed types and size", func(t *testing.T) {
		i, m := getInstance(t)
		expectBackgrounds(m, ws, true)
		require.NoError(t, i.CheckBackgroundUpload(t.Context(), ws, "image/webp; q=1", chats.MaxBackgroundSize))
		expectBackgrounds(m, ws, true)
		require.ErrorIs(t, i.CheckBackgroundUpload(t.Context(), ws, "image/gif", 10), chats.ErrInvalidBackground)
		expectBackgrounds(m, ws, true)
		require.ErrorIs(
			t,
			i.CheckBackgroundUpload(
				t.Context(),
				ws,
				"image/png",
				chats.MaxBackgroundSize+1,
			),
			chats.ErrInvalidBackground,
		)
	})

	t.Run("the shared ones and the actor's own", func(t *testing.T) {
		i, m := getInstance(t)
		expectBackgrounds(m, ws, true)
		b := testBackground{ws: ws, id: types.NewIDV7Random(), owner: other, shared: true}
		m.read.ExpectQuery("-- name: SelectCallBackgrounds").WithArgs(ws, me).WillReturnRows(b.rows(m.read))
		list, err := i.Backgrounds(t.Context(), ws, chats.Actor{User: me})
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, b.id, list[0].ID)
		assert.Equal(t, other, list[0].Owner)
		assert.True(t, list[0].Shared)
		assert.Equal(t, int32(1920), *list[0].Width)
	})
}

func TestInstance_AddBackground(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	file := types.NewIDV7Random()
	fileRow := func(conn pgxmock.PgxConnIface, uploader types.IDV7, background bool) *pgxmock.Rows {
		return conn.NewRows(backgroundFileColumns).AddRow(file, ws, types.NewNullIDV7FromIDV7(&uploader),
			repository.FileStatusReady, "image/jpeg", int64(2048), background)
	}

	t.Run("a ready image the actor registered as a background", func(t *testing.T) {
		i, m := getInstance(t)
		expectBackgrounds(m, ws, true)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectBackgroundFile").WithArgs(file).WillReturnRows(fileRow(m.write, me, true))
		expectBackgroundCounts(m, ws, me, 4, 2, 10)
		m.write.ExpectExec("-- name: InsertCallBackground").WithArgs(ws, file, me, true).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectQuery("-- name: SelectCallBackground :one").WithArgs(ws, file).
			WillReturnRows(testBackground{ws: ws, id: file, owner: me, shared: true}.rows(m.write))
		m.write.ExpectCommit()

		b, err := i.AddBackground(t.Context(), ws, file, true, chats.Actor{User: me})
		require.NoError(t, err)
		assert.Equal(t, file, b.ID)
		assert.True(t, b.Shared)
	})

	t.Run("not someone else's file, nor one not registered as a background", func(t *testing.T) {
		for _, c := range []struct {
			uploader   types.IDV7
			background bool
		}{{types.NewIDV7Random(), true}, {me, false}} {
			i, m := getInstance(t)
			expectBackgrounds(m, ws, true)
			m.write.ExpectBegin()
			m.write.ExpectQuery("-- name: SelectBackgroundFile").WithArgs(file).
				WillReturnRows(fileRow(m.write, c.uploader, c.background))
			m.write.ExpectRollback()
			_, err := i.AddBackground(t.Context(), ws, file, false, chats.Actor{User: me})
			require.ErrorIs(t, err, chats.ErrInvalidBackground)
		}
	})

	t.Run("within the limits", func(t *testing.T) {
		for _, c := range []struct {
			owned, ownedShared, shared int64
			share                      bool
			err                        error
		}{
			{chats.MaxBackgrounds, 0, 0, false, chats.ErrTooManyBackgrounds},
			{2, chats.MaxSharedBackgroundsPerUser, 3, true, chats.ErrTooManySharedBackgrounds},
			{2, 0, chats.MaxSharedBackgrounds, true, chats.ErrTooManySharedBackgrounds},
		} {
			i, m := getInstance(t)
			expectBackgrounds(m, ws, true)
			m.write.ExpectBegin()
			m.write.ExpectQuery("-- name: SelectBackgroundFile").
				WithArgs(file).
				WillReturnRows(fileRow(m.write, me, true))
			expectBackgroundCounts(m, ws, me, c.owned, c.ownedShared, c.shared)
			m.write.ExpectRollback()
			_, err := i.AddBackground(t.Context(), ws, file, c.share, chats.Actor{User: me})
			require.ErrorIs(t, err, c.err)
		}
	})
}

func TestInstance_SetBackgroundShared(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	id := types.NewIDV7Random()
	expectGetBackground := func(m *mocks, b testBackground) {
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectCallBackground :one").WithArgs(ws, id).WillReturnRows(b.rows(m.write))
	}

	t.Run("its owner shares it, within the limits", func(t *testing.T) {
		i, m := getInstance(t)
		expectGetBackground(m, testBackground{ws: ws, id: id, owner: me})
		expectBackgroundCounts(m, ws, me, 4, 1, 10)
		m.write.ExpectExec("-- name: UpdateCallBackgroundShared").WithArgs(true, ws, id).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectCommit()
		b, err := i.SetBackgroundShared(t.Context(), ws, id, true, chats.Actor{User: me})
		require.NoError(t, err)
		assert.True(t, b.Shared)
	})

	t.Run("a workspace admin stops sharing someone's, but cannot share it", func(t *testing.T) {
		i, m := getInstance(t)
		admin := chats.Actor{User: me, WorkspaceAdmin: true}
		expectGetBackground(m, testBackground{ws: ws, id: id, owner: other, shared: true})
		m.write.ExpectExec("-- name: UpdateCallBackgroundShared").WithArgs(false, ws, id).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectCommit()
		b, err := i.SetBackgroundShared(t.Context(), ws, id, false, admin)
		require.NoError(t, err)
		assert.False(t, b.Shared)

		// Someone else's private background is not even seen.
		expectGetBackground(m, testBackground{ws: ws, id: id, owner: other})
		m.write.ExpectRollback()
		_, err = i.SetBackgroundShared(t.Context(), ws, id, true, admin)
		require.ErrorIs(t, err, chats.ErrNoSuchBackground)
	})

	t.Run("others cannot stop sharing it", func(t *testing.T) {
		i, m := getInstance(t)
		expectGetBackground(m, testBackground{ws: ws, id: id, owner: other, shared: true})
		m.write.ExpectRollback()
		_, err := i.SetBackgroundShared(t.Context(), ws, id, false, chats.Actor{User: me})
		require.ErrorIs(t, err, chats.ErrForbidden)
	})
}

func TestInstance_DeleteBackground(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	id := types.NewIDV7Random()
	expectGetBackground := func(m *mocks, b testBackground) {
		m.read.ExpectQuery("-- name: SelectCallBackground :one").WithArgs(ws, id).WillReturnRows(b.rows(m.read))
	}

	t.Run("its owner, or a workspace admin for a shared one, deletes it with its file", func(t *testing.T) {
		i, m := getInstance(t)
		expectGetBackground(m, testBackground{ws: ws, id: id, owner: me})
		m.files.On("Delete", mock.Anything, id).Return(nil).Once()
		require.NoError(t, i.DeleteBackground(t.Context(), ws, id, chats.Actor{User: me}))

		expectGetBackground(m, testBackground{ws: ws, id: id, owner: other, shared: true})
		m.files.On("Delete", mock.Anything, id).Return(nil).Once()
		require.NoError(t, i.DeleteBackground(t.Context(), ws, id, chats.Actor{User: me, WorkspaceAdmin: true}))
	})

	t.Run("not someone else's", func(t *testing.T) {
		i, m := getInstance(t)
		expectGetBackground(m, testBackground{ws: ws, id: id, owner: other, shared: true})
		require.ErrorIs(t, i.DeleteBackground(t.Context(), ws, id, chats.Actor{User: me}), chats.ErrForbidden)
	})
}

func TestInstance_CheckBackgroundFileAccess(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	id := types.NewIDV7Random()

	i, m := getInstance(t)
	require.NoError(t, i.CheckBackgroundFileAccess(t.Context(), ws, id, &me, chats.Actor{User: me}))

	m.read.ExpectQuery("-- name: SelectCallBackground :one").WithArgs(ws, id).
		WillReturnRows(testBackground{ws: ws, id: id, owner: other, shared: true}.rows(m.read))
	require.NoError(t, i.CheckBackgroundFileAccess(t.Context(), ws, id, &other, chats.Actor{User: me}))

	m.read.ExpectQuery("-- name: SelectCallBackground :one").WithArgs(ws, id).
		WillReturnRows(testBackground{ws: ws, id: id, owner: other}.rows(m.read))
	require.ErrorIs(t, i.CheckBackgroundFileAccess(t.Context(), ws, id, &other, chats.Actor{User: me}),
		chats.ErrNoSuchFile)

	// Registered but not made a background yet: its uploader only.
	m.read.ExpectQuery("-- name: SelectCallBackground :one").WithArgs(ws, id).WillReturnError(errNoRows)
	require.ErrorIs(t, i.CheckBackgroundFileAccess(t.Context(), ws, id, &other, chats.Actor{User: me}),
		chats.ErrNoSuchFile)
}
