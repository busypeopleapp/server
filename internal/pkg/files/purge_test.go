package files_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/files"
)

func Test_Instance_DeleteWorkspaceFiles(t *testing.T) {
	t.Run("deletes every file with its bytes until none is left", func(t *testing.T) {
		i, m := getInstance(t)
		f := testDBFile()

		m.write.ExpectQuery("-- name: SelectWorkspaceFileIDs").WithArgs(testWorkspaceID, int32(500)).
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(testFileID))
		m.read.ExpectQuery("-- name: SelectFileByID").WithArgs(testFileID).WillReturnRows(fileRows(f))
		m.read.ExpectQuery("-- name: SelectFileVariants").WithArgs(testFileID).
			WillReturnRows(pgxmock.NewRows(variantColumns))
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SumFileVariantBytes").WithArgs(testFileID).
			WillReturnRows(pgxmock.NewRows([]string{"sum"}).AddRow(int64(0)))
		m.write.ExpectExec("-- name: DeleteFileVariants").WithArgs(testFileID).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		m.write.ExpectExec("-- name: DeleteFile").WithArgs(testFileID).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		m.write.ExpectCommit()
		m.storage.On("Driver", testStorageID).Return(m.driver, nil).Once()
		m.driver.On("Delete", mock.Anything, f.Path).Return(nil).Once()
		m.write.ExpectQuery("-- name: SelectWorkspaceFileIDs").WithArgs(testWorkspaceID, int32(500)).
			WillReturnRows(pgxmock.NewRows([]string{"id"}))

		n, err := i.DeleteWorkspaceFiles(t.Context(), testWorkspaceID)
		require.NoError(t, err)
		assert.Equal(t, 1, n)
	})

	t.Run("a workspace without files deletes nothing", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectQuery("-- name: SelectWorkspaceFileIDs").WithArgs(testWorkspaceID, int32(500)).
			WillReturnRows(pgxmock.NewRows([]string{"id"}))

		n, err := i.DeleteWorkspaceFiles(t.Context(), testWorkspaceID)
		require.NoError(t, err)
		assert.Zero(t, n)
	})

	t.Run("files listed but not readable are left to a later run", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectQuery("-- name: SelectWorkspaceFileIDs").WithArgs(testWorkspaceID, int32(500)).
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(testFileID))
		m.read.ExpectQuery("-- name: SelectFileByID").WithArgs(testFileID).WillReturnError(db.ErrNoRows)

		n, err := i.DeleteWorkspaceFiles(t.Context(), testWorkspaceID)
		require.ErrorIs(t, err, files.ErrWorkspaceFilesLeft)
		assert.Zero(t, n)
	})

	t.Run("a listing failure is returned", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectQuery("-- name: SelectWorkspaceFileIDs").WithArgs(testWorkspaceID, int32(500)).
			WillReturnError(assert.AnError)

		_, err := i.DeleteWorkspaceFiles(t.Context(), testWorkspaceID)
		require.Error(t, err)
	})
}
