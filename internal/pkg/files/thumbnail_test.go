package files_test

import (
	"bytes"
	"crypto/sha256"
	"image"
	"image/color"
	"image/png"
	"io"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// testPNG encodes a square gradient, large enough to be worth scaling down.
func testPNG(t testing.TB, size int) []byte {
	t.Helper()

	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		for x := range size {
			img.Set(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 128, A: 255})
		}
	}

	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func Test_Instance_Thumbnails(t *testing.T) {
	t.Run("an uploaded image gains a rendition per configured width", func(t *testing.T) {
		i, m := getInstance(t)

		content := testPNG(t, 256)
		sum := sha256.Sum256(content)

		row := testDBFile()
		row.MimeType = "image/png"
		row.Name = "picture.png"
		row.DeclaredBytes = int64(len(content))

		m.read.ExpectQuery("-- name: SelectFileByID").
			WithArgs(testFileID).
			WillReturnRows(fileRows(row)).
			Times(1)
		m.storage.On("Driver", testStorageID).Return(m.driver, nil)
		expectMaxSize(m, 1<<20)

		m.driver.On("Put", mock.Anything, row.Path, mock.Anything).
			Return(nil).
			Run(drainReader(t)).
			Once()

		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: MarkFileReady").
			// The probe reads the dimensions off the stream.
			WithArgs(testFileID, int64(len(content)), sum[:], db.FromInt4(256), db.FromInt4(256)).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectExec("-- name: AddStorageUsedBytes").
			WithArgs(testStorageID, int64(len(content))).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectCommit()

		ready := row
		ready.Status = repository.FileStatusReady
		ready.SizeBytes = int64(len(content))
		ready.ContentHash = sum[:]
		m.read.ExpectQuery("-- name: SelectFileByID").
			WithArgs(testFileID).
			WillReturnRows(fileRows(ready)).
			Times(1)
		m.read.ExpectQuery("-- name: SelectFileByID").
			WithArgs(testFileID).
			WillReturnRows(fileRows(ready)).
			Times(1)

		m.settings.On(
			"GetBool", mock.Anything, settings.FilesCategory, settings.FilesThumbnailsEnabled,
		).Return(true, nil).Once()
		m.settings.On(
			"GetString", mock.Anything, settings.FilesCategory, settings.FilesThumbnailWidths,
		).Return("128", nil).Once()

		m.driver.On("Get", mock.Anything, row.Path).
			Return(io.NopCloser(bytes.NewReader(content)), nil).Once()

		variantPath := row.Path + ".variants/thumbnail-128"
		m.driver.On("Put", mock.Anything, variantPath, mock.Anything).
			Return(nil).
			Run(drainReader(t)).
			Once()

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertFileVariant").
			WithArgs(anyArgs(7)...).
			WillReturnRows(testVariantRows(&repository.FilesVariant{
				ID:        types.NewIDV7Random(),
				File:      testFileID,
				Kind:      repository.FileVariantKindThumbnail,
				Width:     128,
				Height:    128,
				MimeType:  "image/png",
				SizeBytes: 512,
				Path:      variantPath,
				CreatedAt: time.Now(),
			})).
			Times(1)
		m.write.ExpectExec("-- name: AddStorageUsedBytes").
			WithArgs(testStorageID, pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectCommit()

		rendered := testhelpers.WatchMetric(t, "bp_files_renditions_total", "result", "ok")
		got, err := i.Upload(t.Context(), testFileID, bytes.NewReader(content))
		require.NoError(t, err)
		assert.True(t, got.IsReady())
		rendered(1)
	})

	t.Run("a width at or above the source is skipped rather than upscaled", func(t *testing.T) {
		i, m := getInstance(t)

		content := testPNG(t, 64)
		sum := sha256.Sum256(content)

		row := testDBFile()
		row.MimeType = "image/png"
		row.DeclaredBytes = int64(len(content))

		m.read.ExpectQuery("-- name: SelectFileByID").
			WithArgs(testFileID).
			WillReturnRows(fileRows(row)).
			Times(1)
		m.storage.On("Driver", testStorageID).Return(m.driver, nil)
		expectMaxSize(m, 1<<20)

		m.driver.On("Put", mock.Anything, row.Path, mock.Anything).
			Return(nil).
			Run(drainReader(t)).
			Once()

		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: MarkFileReady").
			// The probe reads the dimensions off the stream.
			WithArgs(testFileID, int64(len(content)), sum[:], db.FromInt4(64), db.FromInt4(64)).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectExec("-- name: AddStorageUsedBytes").
			WithArgs(testStorageID, int64(len(content))).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectCommit()

		ready := row
		ready.Status = repository.FileStatusReady
		ready.SizeBytes = int64(len(content))
		ready.ContentHash = sum[:]
		m.read.ExpectQuery("-- name: SelectFileByID").
			WithArgs(testFileID).
			WillReturnRows(fileRows(ready)).
			Times(1)
		m.read.ExpectQuery("-- name: SelectFileByID").
			WithArgs(testFileID).
			WillReturnRows(fileRows(ready)).
			Times(1)

		m.settings.On(
			"GetBool", mock.Anything, settings.FilesCategory, settings.FilesThumbnailsEnabled,
		).Return(true, nil).Once()
		// 128 is wider than the 64px source, so nothing is generated.
		m.settings.On(
			"GetString", mock.Anything, settings.FilesCategory, settings.FilesThumbnailWidths,
		).Return("128", nil).Once()

		m.driver.On("Get", mock.Anything, row.Path).
			Return(io.NopCloser(bytes.NewReader(content)), nil).Once()

		got, err := i.Upload(t.Context(), testFileID, bytes.NewReader(content))
		require.NoError(t, err)
		assert.True(t, got.IsReady())
	})

	t.Run("a non-image upload never reaches the thumbnail path", func(t *testing.T) {
		i, m := getInstance(t)

		content := "%PDF-1.4 body"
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

		m.read.ExpectQuery("-- name: SelectFileByID").
			WithArgs(testFileID).
			WillReturnRows(fileRows(readyRow(int64(len(content)), sum[:]))).
			Times(1)
		m.read.ExpectQuery("-- name: SelectFileByID").
			WithArgs(testFileID).
			WillReturnRows(fileRows(readyRow(int64(len(content)), sum[:]))).
			Times(1)

		// No settings lookups: the media type short-circuits first.
		got, err := i.Upload(t.Context(), testFileID, bytes.NewReader([]byte(content)))
		require.NoError(t, err)
		assert.True(t, got.IsReady())
	})
}

// drainReader consumes the reader a driver is handed, the way a real
// backend would, so the counting and hashing wrappers see every byte.
func drainReader(t testing.TB) func(mock.Arguments) {
	t.Helper()

	return func(args mock.Arguments) {
		reader, ok := args.Get(2).(io.Reader)
		require.True(t, ok)
		_, err := io.Copy(io.Discard, reader)
		require.NoError(t, err)
	}
}
