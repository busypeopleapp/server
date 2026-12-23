package files_test

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"strings"
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_CreateProfilePicture(t *testing.T) {
	refusals := []struct {
		name    string
		body    []byte
		problem files.PictureProblem
	}{
		{"not an image", []byte("%PDF-1.4 hello"), files.PictureFormat},
		{"not square", encodePNG(t, solid(300, 200, color.NRGBA{R: 200, A: 255})), files.PictureNotSquare},
		{"too small", encodePNG(t, solid(100, 100, color.NRGBA{R: 200, A: 255})), files.PictureTooSmall},
		{"too large", encodePNG(t, solid(2049, 2049, color.NRGBA{R: 200, A: 255})), files.PictureTooLarge},
		{"animated", animatedGIF(t), files.PictureAnimated},
		{"too heavy", bytes.Repeat([]byte{0}, files.ProfilePictureMaxBytes+1), files.PictureTooHeavy},
	}
	for _, tc := range refusals {
		t.Run("refuses an image "+tc.name, func(t *testing.T) {
			i, _ := getInstance(t)

			_, err := i.CreateProfilePicture(t.Context(), testWorkspaceID, testUploaderID, bytes.NewReader(tc.body))
			require.ErrorIs(t, err, files.ErrInvalidPicture)
			var picErr *files.PictureError
			require.ErrorAs(t, err, &picErr)
			assert.Equal(t, tc.problem, picErr.Problem)
		})
	}

	t.Run("accepts sides differing by one pixel", func(t *testing.T) {
		i, m := getInstance(t)
		ws := testWorkspace(t, types.NewNullIDV7FromIDV7(&testStorageID), types.NullIDV7{})
		m.workspaces.On("Get", mock.Anything, testWorkspaceID).Return(ws, nil).Once()
		m.storage.On("Driver", testStorageID).Return(m.driver, nil).Once()
		m.storage.On("Driver", testStorageID).Return(m.driver, nil).Once()
		m.write.ExpectQuery("-- name: InsertFile").WithArgs(anyArgs(12)...).WillReturnError(io.ErrUnexpectedEOF)

		body := encodePNG(t, solid(201, 200, color.NRGBA{R: 200, A: 255}))
		_, err := i.CreateProfilePicture(t.Context(), testWorkspaceID, testUploaderID, bytes.NewReader(body))
		require.Error(t, err)
		require.NotErrorIs(t, err, files.ErrInvalidPicture)
	})

	t.Run("stores the picture re-encoded with its three avatars and its color", func(t *testing.T) {
		i, m := getInstance(t)
		ws := testWorkspace(t, types.NewNullIDV7FromIDV7(&testStorageID), types.NullIDV7{})
		m.workspaces.On("Get", mock.Anything, testWorkspaceID).Return(ws, nil).Once()
		m.storage.On("Driver", testStorageID).Return(m.driver, nil).Once()
		m.storage.On("Driver", testStorageID).Return(m.driver, nil).Once()

		row := testDBFile()
		row.ProfilePicture = true
		row.MimeType = "image/jpeg"
		row.Name = "profile-picture.jpg"
		args := anyArgs(12)
		args[10] = true  // profile_picture
		args[11] = false // emoji
		m.write.ExpectQuery("-- name: InsertFile").WithArgs(args...).WillReturnRows(fileRows(row))

		var stored [][]byte
		keep := func(args mock.Arguments) {
			b, err := io.ReadAll(args.Get(2).(io.Reader))
			require.NoError(t, err)
			stored = append(stored, b)
		}
		m.driver.On("Put", mock.Anything, row.Path, mock.Anything).Return(nil).Run(keep).Once()
		for _, w := range []string{"64", "128", "256"} {
			m.driver.On("Put", mock.Anything, row.Path+".variants/avatar-"+w, mock.Anything).
				Return(nil).Run(keep).Once()
		}

		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: MarkFileReady").
			WithArgs(testFileID, pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		for _, w := range files.AvatarWidths {
			m.write.ExpectQuery("-- name: InsertFileVariant").
				WithArgs(testFileID, repository.FileVariantKindAvatar, w, w, "image/jpeg", pgxmock.AnyArg(),
					row.Path+".variants/avatar-"+itoa(w)).
				WillReturnRows(testVariantRows(&repository.FilesVariant{
					ID: types.NewIDV7Random(), File: testFileID, Kind: repository.FileVariantKindAvatar,
					Width: w, Height: w, MimeType: "image/jpeg", Path: "x",
				}))
		}
		m.write.ExpectExec("-- name: AddStorageUsedBytes").
			WithArgs(testStorageID, pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectCommit()
		ready := testDBFile()
		ready.ProfilePicture = true
		ready.Status = repository.FileStatusReady
		m.read.ExpectQuery("-- name: SelectFileByID").WithArgs(testFileID).WillReturnRows(fileRows(ready))

		// A 1000×1000 opaque JPEG, mostly blue.
		src := solid(1000, 1000, color.NRGBA{R: 20, G: 60, B: 200, A: 255})
		var buf bytes.Buffer
		require.NoError(t, jpeg.Encode(&buf, src, nil))

		got, err := i.CreateProfilePicture(t.Context(), testWorkspaceID, testUploaderID, &buf)
		require.NoError(t, err)
		assert.True(t, got.File.ProfilePicture())
		require.Len(t, stored, 4)
		for n, want := range []int{512, 64, 128, 256} {
			cfg, format, decErr := image.DecodeConfig(bytes.NewReader(stored[n]))
			require.NoError(t, decErr)
			assert.Equal(t, "jpeg", format)
			assert.Equal(t, want, cfg.Width)
			assert.Equal(t, want, cfg.Height)
		}
		assert.True(t, strings.HasPrefix(got.Color, "#"))
		assert.Len(t, got.Color, 7)
	})
}

func Test_DominantColor(t *testing.T) {
	t.Run("the fullest bucket wins over a smaller one", func(t *testing.T) {
		img := solid(10, 10, color.NRGBA{R: 40, G: 90, B: 200, A: 255})
		for x := range 3 {
			img.Set(x, 0, color.NRGBA{R: 250, G: 10, B: 10, A: 255})
		}
		assert.Equal(t, "#285ac8", files.DominantColor(img))
	})

	t.Run("transparent pixels are ignored", func(t *testing.T) {
		img := solid(10, 10, color.NRGBA{A: 0})
		img.Set(0, 0, color.NRGBA{R: 40, G: 90, B: 200, A: 255})
		assert.Equal(t, "#285ac8", files.DominantColor(img))
	})

	t.Run("a fully transparent image is mid grey", func(t *testing.T) {
		assert.Equal(t, "#808080", files.DominantColor(solid(4, 4, color.NRGBA{})))
	})

	t.Run("lightness is kept between a quarter and three quarters", func(t *testing.T) {
		assert.Equal(t, "#bfbfbf", files.DominantColor(solid(4, 4, color.NRGBA{R: 255, G: 255, B: 255, A: 255})))
		assert.Equal(t, "#404040", files.DominantColor(solid(4, 4, color.NRGBA{A: 255})))
	})
}

func solid(w, h int, c color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func animatedGIF(t *testing.T) []byte {
	t.Helper()
	palette := color.Palette{color.Black, color.White}
	frame := func() *image.Paletted { return image.NewPaletted(image.Rect(0, 0, 200, 200), palette) }
	var buf bytes.Buffer
	require.NoError(t, gif.EncodeAll(&buf, &gif.GIF{
		Image: []*image.Paletted{frame(), frame()},
		Delay: []int{10, 10},
	}))
	return buf.Bytes()
}

func itoa(v int32) string {
	return map[int32]string{64: "64", 128: "128", 256: "256"}[v]
}
