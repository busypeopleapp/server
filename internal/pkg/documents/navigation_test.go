package documents_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_Purge(t *testing.T) {
	ws, doc := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a page not in the trash is not deleted", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectDocumentByID").WithArgs(doc).
			WillReturnRows(m.read.NewRows(documentRowColumns).AddRow(docRow{ID: doc, Workspace: ws}.values()...))
		require.ErrorIs(t, i.Purge(t.Context(), ws, doc, nil), documents.ErrNotTrashed)
	})
}

func Test_Instance_PurgeTrash(t *testing.T) {
	ws, folder := types.NewIDV7Random(), types.NewIDV7Random()
	now := time.Now()

	i, m := getInstance(t)
	m.write.ExpectBegin()
	m.write.ExpectQuery("SELECT pg_try_advisory_xact_lock").WithArgs("documents.trash").
		WillReturnRows(pgxmock.NewRows([]string{"locked"}).AddRow(true))
	// The folder is past the 7 days kept; the page not yet.
	m.write.ExpectQuery("-- name: SelectExpiredTrash").WithArgs(int32(200), pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"kind", "id", "workspace", "trashed_at"}).
			AddRow("folder", folder, ws, now.Add(-10*24*time.Hour)).
			AddRow("page", types.NewIDV7Random(), ws, now.Add(-3*24*time.Hour)))
	m.wsSettings.On("Int", mock.Anything, ws, documents.WorkspaceTrashRetention).Return(int64(7), nil).Once()
	m.write.ExpectExec("-- name: DeleteFolder").WithArgs(folder).WillReturnResult(pgxmock.NewResult("DELETE", 1))
	m.write.ExpectCommit()

	n, err := i.PurgeTrash(t.Context(), now)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
}

func Test_Instance_PruneVersions(t *testing.T) {
	ws, plain, coedited := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	i, m := getInstance(t)
	m.write.ExpectBegin()
	m.write.ExpectQuery("SELECT pg_try_advisory_xact_lock").WithArgs("documents.versions").
		WillReturnRows(pgxmock.NewRows([]string{"locked"}).AddRow(true))
	m.write.ExpectQuery("-- name: SelectVersionHeavyDocuments").WithArgs(int32(200), int64(10)).
		WillReturnRows(pgxmock.NewRows([]string{"id", "workspace", "latest", "versions", "snapshot_version"}).
			AddRow(plain, ws, int32(30), int64(30), pgtype.Int4{}).
			AddRow(coedited, ws, int32(30), int64(30), pgtype.Int4{Int32: 15, Valid: true}))
	m.wsSettings.On("Int", mock.Anything, ws, documents.WorkspaceVersionsKept).Return(int64(10), nil).Once()
	m.write.ExpectExec("-- name: DeleteVersionsUpTo").WithArgs(plain, int32(20)).
		WillReturnResult(pgxmock.NewResult("DELETE", 20))
	// The co-editing snapshot (version 15) is kept.
	m.write.ExpectExec("-- name: DeleteVersionsUpTo").WithArgs(coedited, int32(14)).
		WillReturnResult(pgxmock.NewResult("DELETE", 14))
	m.write.ExpectCommit()

	n, err := i.PruneVersions(t.Context())
	require.NoError(t, err)
	assert.Equal(t, int64(34), n)
}

func Test_Instance_PurgeItems(t *testing.T) {
	ws, actor := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a trashed folder goes with what it holds, and is told", func(t *testing.T) {
		i, m := getInstance(t)
		folder := types.NewIDV7Random()
		expectFolder(m.read, folder, ws, folderRow{trashed: true})
		m.read.ExpectQuery("-- name: SelectFolderTreePages").WithArgs(folder).
			WillReturnRows(pgxmock.NewRows([]string{"id"}))
		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: DeleteFolder").WithArgs(folder).WillReturnResult(pgxmock.NewResult("DELETE", 1))
		expectLive(m, documents.EventFolderDeleted)
		m.write.ExpectCommit()

		require.NoError(t, i.PurgeFolder(t.Context(), ws, folder, &actor))
	})

	t.Run("items not trashed, or gone, are skipped with why", func(t *testing.T) {
		i, m := getInstance(t)
		page, gone, folder := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		m.read.ExpectQuery("-- name: SelectDocumentByID").WithArgs(page).
			WillReturnRows(m.read.NewRows(documentRowColumns).AddRow(docRow{ID: page, Workspace: ws, Name: "Spec"}.values()...))
		m.read.ExpectQuery("-- name: SelectDocumentByID").WithArgs(gone).WillReturnError(pgx.ErrNoRows)
		expectFolder(m.read, folder, ws, folderRow{})

		out, err := i.PurgeItems(t.Context(), ws, []types.IDV7{page, gone}, []types.IDV7{folder}, &actor)
		require.NoError(t, err)
		assert.Empty(t, out.Documents)
		assert.Empty(t, out.Folders)
		assert.Equal(t, []documents.SkippedItem{
			{ID: page, Kind: "page", Reason: documents.SkipNotTrashed},
			{ID: gone, Kind: "page", Reason: documents.SkipGone},
			{ID: folder, Kind: "folder", Reason: documents.SkipNotTrashed},
		}, out.Skipped)
	})
}
