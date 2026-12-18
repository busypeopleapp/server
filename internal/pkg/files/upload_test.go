package files_test

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// readyRow mirrors what MarkFileReady leaves behind.
func readyRow(size int64, contentHash []byte) *repository.File {
	row := testDBFile()
	row.Status = repository.FileStatusReady
	row.SizeBytes = size
	row.ContentHash = contentHash
	row.UploadedAt = db.FromTime(time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))
	return row
}

// expectThumbnailsDisabled keeps a non-image upload from touching the
// thumbnail path, and silences it for sources that are images.
func expectThumbnailsDisabled(m mocks) {
	m.settings.On(
		"GetBool", mock.Anything, settings.FilesCategory, settings.FilesThumbnailsEnabled,
	).Return(false, nil).Maybe()
}

func Test_Instance_Upload(t *testing.T) {
	t.Run("happy path measures, hashes and credits the storage", func(t *testing.T) {
		i, m := getInstance(t)

		content := "%PDF-1.4 hello"
		sum := sha256.Sum256([]byte(content))

		m.read.ExpectQuery("-- name: SelectFileByID").
			WithArgs(testFileID).
			WillReturnRows(fileRows(testDBFile())).
			Times(1)
		m.storage.On("Driver", testStorageID).Return(m.driver, nil).Once()
		expectMaxSize(m, 1<<20)

		m.driver.On("Put", mock.Anything, testDBFile().Path, mock.Anything).
			Return(nil).
			Run(drainReader(t)).
			Once()

		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: MarkFileReady").
			WithArgs(testFileID, int64(len(content)), sum[:], pgtype.Int4{}, pgtype.Int4{}).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectExec("-- name: AddStorageUsedBytes").
			WithArgs(testStorageID, int64(len(content))).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectCommit()

		ready := readyRow(int64(len(content)), sum[:])
		// Two separate expectations rather than Times(2): pgxmock
		// hands out one cursor per WillReturnRows, and a reused one
		// comes back exhausted.
		m.read.ExpectQuery("-- name: SelectFileByID").
			WithArgs(testFileID).
			WillReturnRows(fileRows(ready)).
			Times(1)
		m.read.ExpectQuery("-- name: SelectFileByID").
			WithArgs(testFileID).
			WillReturnRows(fileRows(ready)).
			Times(1)

		expectThumbnailsDisabled(m)

		uploaded := testhelpers.WatchMetric(t, "bp_files_uploads_total", "result", "ok")
		sized := testhelpers.WatchMetric(t, "bp_files_uploads_size_bytes")
		got, err := i.Upload(t.Context(), testFileID, strings.NewReader(content))
		require.NoError(t, err)
		uploaded(1)
		sized(1)
		assert.True(t, got.IsReady())
		assert.Equal(t, int64(len(content)), got.SizeBytes())
		assert.Equal(t, hex.EncodeToString(sum[:]), hex.EncodeToString(got.ContentHash()))
	})

	t.Run("an image whose header does not decode is stored without dimensions", func(t *testing.T) {
		i, m := getInstance(t)

		// A valid PNG signature sniffs as image/png, but the header
		// chunk is missing so DecodeConfig gives up.
		content := "\x89PNG\r\n\x1a\ntruncated"
		sum := sha256.Sum256([]byte(content))

		row := testDBFile()
		row.MimeType = "image/png"

		m.read.ExpectQuery("-- name: SelectFileByID").
			WithArgs(testFileID).
			WillReturnRows(fileRows(row)).
			Times(1)
		m.storage.On("Driver", testStorageID).Return(m.driver, nil).Once()
		expectMaxSize(m, 1<<20)

		m.driver.On("Put", mock.Anything, row.Path, mock.Anything).
			Return(nil).
			Run(drainReader(t)).
			Once()

		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: MarkFileReady").
			WithArgs(testFileID, int64(len(content)), sum[:], pgtype.Int4{}, pgtype.Int4{}).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectExec("-- name: AddStorageUsedBytes").
			WithArgs(testStorageID, int64(len(content))).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectCommit()

		ready := readyRow(int64(len(content)), sum[:])
		ready.MimeType = "image/png"
		m.read.ExpectQuery("-- name: SelectFileByID").
			WithArgs(testFileID).
			WillReturnRows(fileRows(ready)).
			Times(1)
		m.read.ExpectQuery("-- name: SelectFileByID").
			WithArgs(testFileID).
			WillReturnRows(fileRows(ready)).
			Times(1)

		expectThumbnailsDisabled(m)

		got, err := i.Upload(t.Context(), testFileID, strings.NewReader(content))
		require.NoError(t, err)
		_, _, ok := got.Dimensions()
		assert.False(t, ok)
	})

	t.Run("a file that already has content is refused", func(t *testing.T) {
		i, m := getInstance(t)

		m.read.ExpectQuery("-- name: SelectFileByID").
			WithArgs(testFileID).
			WillReturnRows(fileRows(readyRow(10, []byte("x")))).
			Times(1)

		got, err := i.Upload(t.Context(), testFileID, strings.NewReader("more"))
		require.ErrorIs(t, err, files.ErrNotPending)
		assert.Nil(t, got)
	})

	t.Run("content contradicting an image declaration is refused before any write", func(t *testing.T) {
		i, m := getInstance(t)

		row := testDBFile()
		row.MimeType = "image/png"
		row.Name = "innocent.png"

		m.read.ExpectQuery("-- name: SelectFileByID").
			WithArgs(testFileID).
			WillReturnRows(fileRows(row)).
			Times(1)
		m.storage.On("Driver", testStorageID).Return(m.driver, nil).Once()
		expectMaxSize(m, 1<<20)

		// No Put expectation: the HTML must never reach the backend.
		refused := testhelpers.WatchMetric(t, "bp_files_uploads_total", "result", "refused")
		got, err := i.Upload(
			t.Context(),
			testFileID,
			strings.NewReader("<html><body><script>alert(1)</script></body></html>"),
		)
		require.ErrorIs(t, err, files.ErrContentMismatch)
		refused(1)
		assert.Nil(t, got)
	})

	t.Run("executable content is refused whatever was declared", func(t *testing.T) {
		i, m := getInstance(t)

		m.read.ExpectQuery("-- name: SelectFileByID").
			WithArgs(testFileID).
			WillReturnRows(fileRows(testDBFile())).
			Times(1)
		m.storage.On("Driver", testStorageID).Return(m.driver, nil).Once()
		expectMaxSize(m, 1<<20)

		got, err := i.Upload(
			t.Context(),
			testFileID,
			strings.NewReader("<!DOCTYPE html><html><head><title>x</title></head></html>"),
		)
		require.ErrorIs(t, err, files.ErrContentMismatch)
		assert.Nil(t, got)
	})

	t.Run("a body past the ceiling is rejected and its partial object removed", func(t *testing.T) {
		i, m := getInstance(t)

		m.read.ExpectQuery("-- name: SelectFileByID").
			WithArgs(testFileID).
			WillReturnRows(fileRows(testDBFile())).
			Times(1)
		m.storage.On("Driver", testStorageID).Return(m.driver, nil).Twice()
		expectMaxSize(m, 8)

		m.driver.On("Put", mock.Anything, testDBFile().Path, mock.Anything).
			Return(nil).
			Run(drainReader(t)).
			Once()
		m.driver.On("Delete", mock.Anything, testDBFile().Path).Return(nil).Once()

		tooLarge := testhelpers.WatchMetric(t, "bp_files_uploads_total", "result", "too_large")
		got, err := i.Upload(t.Context(), testFileID, strings.NewReader("way past the eight byte ceiling"))
		require.ErrorIs(t, err, files.ErrTooLarge)
		tooLarge(1)
		assert.Nil(t, got)
	})

	t.Run("a lost race leaves the storage counter untouched", func(t *testing.T) {
		i, m := getInstance(t)

		content := "%PDF-1.4"
		sum := sha256.Sum256([]byte(content))

		m.read.ExpectQuery("-- name: SelectFileByID").
			WithArgs(testFileID).
			WillReturnRows(fileRows(testDBFile())).
			Times(1)
		m.storage.On("Driver", testStorageID).Return(m.driver, nil).Twice()
		expectMaxSize(m, 1<<20)

		m.driver.On("Put", mock.Anything, testDBFile().Path, mock.Anything).
			Return(nil).
			Run(drainReader(t)).
			Once()

		m.write.ExpectBegin()
		// Zero rows affected: another upload already flipped the row.
		m.write.ExpectExec("-- name: MarkFileReady").
			WithArgs(testFileID, int64(len(content)), sum[:], pgtype.Int4{}, pgtype.Int4{}).
			WillReturnResult(pgxmock.NewResult("UPDATE", 0))
		m.write.ExpectRollback()

		m.driver.On("Delete", mock.Anything, testDBFile().Path).Return(nil).Once()

		got, err := i.Upload(t.Context(), testFileID, strings.NewReader(content))
		require.ErrorIs(t, err, files.ErrNotPending)
		assert.Nil(t, got)
	})

	t.Run("a body heavier than declared is re-checked against the quota", func(t *testing.T) {
		i, m := getInstance(t)

		row := testDBFile()
		row.DeclaredBytes = 4
		content := "a much heavier body than announced"

		m.read.ExpectQuery("-- name: SelectFileByID").
			WithArgs(testFileID).
			WillReturnRows(fileRows(row)).
			Times(1)
		m.storage.On("Driver", testStorageID).Return(m.driver, nil).Twice()
		expectMaxSize(m, 1<<20)

		m.driver.On("Put", mock.Anything, row.Path, mock.Anything).
			Return(nil).
			Run(drainReader(t)).
			Once()

		planID := testUploaderID
		ws := testWorkspace(t, types.NullIDV7{}, types.NewNullIDV7FromIDV7(&planID))
		m.workspaces.On("Get", mock.Anything, testWorkspaceID).Return(ws, nil).Once()
		m.plans.On("Get", mock.Anything, planID).Return(quotaWithStorage(8), nil).Once()
		m.read.ExpectQuery("-- name: SumWorkspaceFileBytes").
			WithArgs(testWorkspaceID).
			WillReturnRows(pgxmock.NewRows([]string{"column_1"}).AddRow(int64(4))).
			Times(1)

		m.driver.On("Delete", mock.Anything, row.Path).Return(nil).Once()

		got, err := i.Upload(t.Context(), testFileID, strings.NewReader(content))
		require.ErrorIs(t, err, files.ErrQuota)
		assert.Nil(t, got)
	})
}
