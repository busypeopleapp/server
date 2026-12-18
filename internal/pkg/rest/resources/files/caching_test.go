package files_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-http-utils/headers"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	filesPkg "busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/rest/resources/files"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_Caching(t *testing.T) {
	t.Run("content carries an immutable cache policy and its hash as ETag", func(t *testing.T) {
		r, m := getInstance(t)
		f := readyFile(t, testWorkspaceID)
		m.files.On("Get", mock.Anything, testFileID).Return(f, nil).Once()
		m.files.On("GetContent", mock.Anything, f).Return(io.NopCloser(strings.NewReader("x")), nil).Once()

		resp, err := r.HandleGetContent(t.Context(), contentInput(t))
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		assert.Equal(t, "private, max-age=31536000, immutable", resp.Headers.Get(headers.CacheControl))
		assert.Equal(t, `"deadbeef"`, resp.Headers.Get(headers.ETag))
	})

	t.Run("content the client holds is not sent again", func(t *testing.T) {
		r, m := getInstance(t)
		m.files.On("Get", mock.Anything, testFileID).Return(readyFile(t, testWorkspaceID), nil).Once()

		req := httptest.NewRequest(http.MethodGet, "/files/x/content", nil)
		req.Header.Set(headers.IfNoneMatch, `"other", W/"deadbeef"`)
		resp, err := r.HandleGetContent(route.WithRequest(t.Context(), req), contentInput(t))
		require.NoError(t, err)
		assert.Equal(t, http.StatusNotModified, resp.StatusCode)
		assert.Nil(t, resp.Body)
		assert.Equal(t, `"deadbeef"`, resp.Headers.Get(headers.ETag))
	})

	t.Run("a rendition the client holds is not sent again", func(t *testing.T) {
		r, m := getInstance(t)
		variantID := types.NewIDV7Random()
		m.files.On("Get", mock.Anything, testFileID).Return(readyFile(t, testWorkspaceID), nil).Once()
		m.files.On("GetVariant", mock.Anything, testFileID, repository.FileVariantKindAvatar, int32(64)).
			Return(filesPkg.VariantFromDB(&repository.FilesVariant{
				ID: variantID, File: testFileID, Kind: repository.FileVariantKindAvatar, Width: 64, Height: 64,
				MimeType: "image/jpeg", CreatedAt: time.Now(),
			}), nil).Once()

		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		req.Header.Set(headers.IfNoneMatch, `"`+variantID.String()+`"`)
		resp, err := r.HandleGetVariant(route.WithRequest(t.Context(), req), files.GetVariantInput{
			AuthenticatedWorkspaceUser: wsUser(t), ID: testFileID, Kind: "avatar", Width: 64,
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusNotModified, resp.StatusCode)
	})
}

func Test_Resource_ProfilePictureFiles(t *testing.T) {
	picture := func(t *testing.T) *filesPkg.File {
		t.Helper()
		return filesPkg.FromDB(&repository.File{
			ID: testFileID, Workspace: testWorkspaceID, Storage: testStorageID, Status: repository.FileStatusReady,
			Name: "profile-picture.jpg", MimeType: "image/jpeg", ProfilePicture: true,
		})
	}

	t.Run("members read a profile picture", func(t *testing.T) {
		r, m := getInstance(t)
		f := picture(t)
		m.files.On("Get", mock.Anything, testFileID).Return(f, nil).Once()
		m.files.On("GetContent", mock.Anything, f).Return(io.NopCloser(strings.NewReader("x")), nil).Once()

		resp, err := r.HandleGetContent(t.Context(), contentInput(t))
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
	})

	t.Run("nobody deletes one through the files routes", func(t *testing.T) {
		r, m := getInstance(t)
		m.files.On("Get", mock.Anything, testFileID).Return(picture(t), nil).Once()

		_, err := r.HandleDelete(t.Context(), files.DeleteInput{AuthenticatedWorkspaceUser: wsUser(t), ID: testFileID})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})
}

func Test_Resource_EmojiFiles(t *testing.T) {
	emoji := func(t *testing.T) *filesPkg.File {
		t.Helper()
		return filesPkg.FromDB(&repository.File{
			ID: testFileID, Workspace: testWorkspaceID, Storage: testStorageID, Status: repository.FileStatusReady,
			Name: "emoji.png", MimeType: "image/png", Emoji: true,
		})
	}

	t.Run("members read a custom emoji's image", func(t *testing.T) {
		r, m := getInstance(t)
		f := emoji(t)
		m.files.On("Get", mock.Anything, testFileID).Return(f, nil).Once()
		m.files.On("GetContent", mock.Anything, f).Return(io.NopCloser(strings.NewReader("x")), nil).Once()

		resp, err := r.HandleGetContent(t.Context(), contentInput(t))
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
	})

	t.Run("nobody deletes one through the files routes, not even its uploader", func(t *testing.T) {
		r, m := getInstance(t)
		m.files.On("Get", mock.Anything, testFileID).Return(emoji(t), nil).Once()

		_, err := r.HandleDelete(t.Context(), files.DeleteInput{AuthenticatedWorkspaceUser: wsUser(t), ID: testFileID})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})
}
