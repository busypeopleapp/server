package files_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	filesPkg "busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/rest/resources/files"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

// backgroundFile builds a ready call background image uploaded by
// `uploader`.
func backgroundFile(t testing.TB, uploader types.IDV7) *filesPkg.File {
	t.Helper()
	return filesPkg.FromDB(&repository.File{
		ID:         testFileID,
		Workspace:  testWorkspaceID,
		Storage:    testStorageID,
		Uploader:   types.NewNullIDV7FromIDV7(&uploader),
		Status:     repository.FileStatusReady,
		Name:       "beach.jpg",
		MimeType:   "image/jpeg",
		SizeBytes:  10,
		Background: true,
	})
}

func Test_Resource_BackgroundFiles(t *testing.T) {
	t.Run("registering one is checked, and marks the file", func(t *testing.T) {
		r, m := getInstance(t)
		in := adminUser(t, false)
		post := files.PostInput{
			AuthenticatedWorkspaceUser: in, Name: "beach.jpg", MimeType: "image/jpeg", Size: 10, Background: true,
		}
		m.chats.On("CheckBackgroundUpload", mock.Anything, testWorkspaceID, "image/jpeg", int64(10)).
			Return(chats.ErrBackgroundsDisabled).Once()
		_, err := r.HandlePost(t.Context(), post)
		assert.Equal(t, resterrors.Forbidden, restType(t, err))

		m.chats.On("CheckBackgroundUpload", mock.Anything, testWorkspaceID, "image/jpeg", int64(10)).
			Return(chats.ErrInvalidBackground).Once()
		_, err = r.HandlePost(t.Context(), post)
		assert.Equal(t, resterrors.InvalidRequest, restType(t, err))

		m.chats.On("CheckBackgroundUpload", mock.Anything, testWorkspaceID, "image/jpeg", int64(10)).Return(nil).Once()
		m.files.On("Create", mock.Anything, mock.MatchedBy(func(p filesPkg.CreateParams) bool {
			return p.Background && p.Chat == nil
		})).Return(backgroundFile(t, in.User.ID()), nil).Once()
		_, err = r.HandlePost(t.Context(), post)
		require.NoError(t, err)
	})

	t.Run("not for a chat too", func(t *testing.T) {
		r, _ := getInstance(t)
		_, err := r.HandlePost(t.Context(), files.PostInput{
			AuthenticatedWorkspaceUser: adminUser(t, false), Name: "a.png", MimeType: "image/png", Size: 3,
			Background: true, Chat: &testChatID,
		})
		assert.Equal(t, resterrors.InvalidRequest, restType(t, err))
	})

	t.Run("reading follows the background's rules, refusals are not found", func(t *testing.T) {
		r, m := getInstance(t)
		in := adminUser(t, false)
		m.files.On("Get", mock.Anything, testFileID).Return(backgroundFile(t, otherUserID), nil).Twice()
		m.chats.On("CheckBackgroundFileAccess", mock.Anything, testWorkspaceID, testFileID, &otherUserID,
			chats.Actor{User: in.User.ID()}).Return(chats.ErrNoSuchFile).Once()
		_, err := r.HandleGetByID(t.Context(), files.GetInput{AuthenticatedWorkspaceUser: in, ID: testFileID})
		assert.Equal(t, resterrors.NotFound, restType(t, err))

		m.chats.On("CheckBackgroundFileAccess", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
			mock.Anything).Return(nil).Once()
		m.files.On("GetVariants", mock.Anything, testFileID).Return(nil, nil).Once()
		_, err = r.HandleGetByID(t.Context(), files.GetInput{AuthenticatedWorkspaceUser: in, ID: testFileID})
		require.NoError(t, err)
	})

	t.Run("only its uploader deletes it", func(t *testing.T) {
		r, m := getInstance(t)
		in := adminUser(t, true)
		m.files.On("Get", mock.Anything, testFileID).Return(backgroundFile(t, otherUserID), nil).Once()
		_, err := r.HandleDelete(t.Context(), files.DeleteInput{AuthenticatedWorkspaceUser: in, ID: testFileID})
		assert.Equal(t, resterrors.NotFound, restType(t, err))

		m.files.On("Get", mock.Anything, testFileID).Return(backgroundFile(t, in.User.ID()), nil).Once()
		m.files.On("Delete", mock.Anything, testFileID).Return(nil).Once()
		_, err = r.HandleDelete(t.Context(), files.DeleteInput{AuthenticatedWorkspaceUser: in, ID: testFileID})
		require.NoError(t, err)
	})
}
