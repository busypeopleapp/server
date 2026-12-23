package files_test

import (
	"bytes"
	"image"
	"image/color"
	"io"
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_CreateEmoji(t *testing.T) {
	refusals := []struct {
		name    string
		body    []byte
		problem files.PictureProblem
	}{
		{"not an image", []byte("%PDF-1.4 hello"), files.PictureFormat},
		{"not square", encodePNG(t, solid(64, 40, color.NRGBA{R: 200, A: 255})), files.PictureNotSquare},
		{"too small", encodePNG(t, solid(31, 31, color.NRGBA{R: 200, A: 255})), files.PictureTooSmall},
		{"too large", encodePNG(t, solid(513, 513, color.NRGBA{R: 200, A: 255})), files.PictureTooLarge},
		{"animated", animatedGIF(t), files.PictureAnimated},
		{"too heavy", bytes.Repeat([]byte{0}, files.EmojiMaxBytes+1), files.PictureTooHeavy},
	}
	for _, tc := range refusals {
		t.Run("refuses an image "+tc.name, func(t *testing.T) {
			i, _ := getInstance(t)

			_, err := i.CreateEmoji(t.Context(), testWorkspaceID, testUploaderID, bytes.NewReader(tc.body))
			var picErr *files.PictureError
			require.ErrorAs(t, err, &picErr)
			assert.Equal(t, tc.problem, picErr.Problem)
		})
	}

	t.Run("stores a transparent image as a 128 pixels PNG, marked emoji, without renditions", func(t *testing.T) {
		i, m := getInstance(t)
		ws := testWorkspace(t, types.NewNullIDV7FromIDV7(&testStorageID), types.NullIDV7{})
		m.workspaces.On("Get", mock.Anything, testWorkspaceID).Return(ws, nil).Once()
		m.storage.On("Driver", testStorageID).Return(m.driver, nil).Once()
		m.storage.On("Driver", testStorageID).Return(m.driver, nil).Once()

		row := testDBFile()
		row.Emoji = true
		row.MimeType = "image/png"
		row.Name = "emoji.png"
		args := anyArgs(12)
		args[4] = "emoji.png"
		args[5] = "image/png"
		args[10] = false // profile_picture
		args[11] = true  // emoji
		m.write.ExpectQuery("-- name: InsertFile").WithArgs(args...).WillReturnRows(fileRows(row))

		var stored []byte
		m.driver.On("Put", mock.Anything, row.Path, mock.Anything).Return(nil).
			Run(func(args mock.Arguments) {
				b, err := io.ReadAll(args.Get(2).(io.Reader))
				require.NoError(t, err)
				stored = b
			}).Once()

		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: MarkFileReady").
			WithArgs(testFileID, pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectExec("-- name: AddStorageUsedBytes").
			WithArgs(testStorageID, pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectCommit()
		ready := testDBFile()
		ready.Emoji = true
		ready.Status = repository.FileStatusReady
		m.read.ExpectQuery("-- name: SelectFileByID").WithArgs(testFileID).WillReturnRows(fileRows(ready))

		// A 401×400 image, half transparent: the tolerated pixel goes.
		src := solid(401, 400, color.NRGBA{R: 250, G: 200, A: 255})
		for y := range 200 {
			for x := range 401 {
				src.SetNRGBA(x, y, color.NRGBA{})
			}
		}

		got, err := i.CreateEmoji(t.Context(), testWorkspaceID, testUploaderID, bytes.NewReader(encodePNG(t, src)))
		require.NoError(t, err)
		assert.True(t, got.Emoji())
		assert.False(t, got.ProfilePicture())
		cfg, format, err := image.DecodeConfig(bytes.NewReader(stored))
		require.NoError(t, err)
		assert.Equal(t, "png", format)
		assert.Equal(t, files.EmojiStoredSize, cfg.Width)
		assert.Equal(t, files.EmojiStoredSize, cfg.Height)
	})

	t.Run("keeps a small image at its size", func(t *testing.T) {
		i, m := getInstance(t)
		ws := testWorkspace(t, types.NewNullIDV7FromIDV7(&testStorageID), types.NullIDV7{})
		m.workspaces.On("Get", mock.Anything, testWorkspaceID).Return(ws, nil).Once()
		m.storage.On("Driver", testStorageID).Return(m.driver, nil).Once()
		m.storage.On("Driver", testStorageID).Return(m.driver, nil).Once()
		m.write.ExpectQuery("-- name: InsertFile").WithArgs(anyArgs(12)...).WillReturnRows(fileRows(testDBFile()))
		var stored []byte
		m.driver.On("Put", mock.Anything, mock.Anything, mock.Anything).Return(nil).
			Run(func(args mock.Arguments) {
				b, err := io.ReadAll(args.Get(2).(io.Reader))
				require.NoError(t, err)
				stored = b
			}).Once()
		// The transaction fails: what was written is removed.
		m.write.ExpectBegin().WillReturnError(io.ErrUnexpectedEOF)
		m.driver.On("Delete", mock.Anything, mock.Anything).Return(nil).Once()
		m.write.ExpectExec("-- name: DeleteFile").WithArgs(testFileID).WillReturnResult(pgxmock.NewResult("DELETE", 1))

		body := encodePNG(t, solid(48, 48, color.NRGBA{R: 200, A: 255}))
		_, err := i.CreateEmoji(t.Context(), testWorkspaceID, testUploaderID, bytes.NewReader(body))
		require.Error(t, err)
		cfg, _, decErr := image.DecodeConfig(bytes.NewReader(stored))
		require.NoError(t, decErr)
		assert.Equal(t, 48, cfg.Width)
	})
}
