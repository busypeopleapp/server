package files_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	filesPkg "busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resources/files"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

var (
	testChatID, _    = types.NewIDV7("0199aa00-0000-7000-8000-0000000000c1")
	testMessageID, _ = types.NewIDV7("0199aa00-0000-7000-8000-0000000000d1")
	otherUserID, _   = types.NewIDV7("0199aa00-0000-7000-8000-0000000000e1")
)

// chatFile builds a ready file of testChatID, uploaded by `uploader` and
// attached to `message` (nil: not sent yet).
func chatFile(t testing.TB, uploader types.IDV7, message *types.IDV7) *filesPkg.File {
	t.Helper()
	return filesPkg.FromDB(chatFileRow(uploader, message))
}

// removedFile is a chatFile that an edit took out of its message.
func removedFile(t testing.TB, uploader types.IDV7) *filesPkg.File {
	t.Helper()
	row := chatFileRow(uploader, &testMessageID)
	row.RemovedAt = db.FromTime(time.Now())
	return filesPkg.FromDB(row)
}

func chatFileRow(uploader types.IDV7, message *types.IDV7) *repository.File {
	return &repository.File{
		ID:          testFileID,
		Workspace:   testWorkspaceID,
		Storage:     testStorageID,
		Uploader:    types.NewNullIDV7FromIDV7(&uploader),
		Status:      repository.FileStatusReady,
		Name:        "photo.png",
		MimeType:    "image/png",
		SizeBytes:   10,
		Chat:        types.NewNullIDV7FromIDV7(&testChatID),
		ChatMessage: types.NewNullIDV7FromIDV7(message),
	}
}

// adminUser is the request user, a workspace admin or not.
func adminUser(t *testing.T, admin bool) workspace.AuthenticatedWorkspaceUser {
	t.Helper()
	in := wsUser(t)
	w := wsMocks.NewWorkspace(t)
	w.On("IsAdmin", mock.Anything, in.User.ID()).Return(admin, nil).Maybe()
	in.Workspace = w
	return in
}

func restType(t *testing.T, err error) resterrors.ErrorType {
	t.Helper()
	var restErr *resterrors.Error
	require.ErrorAs(t, err, &restErr)
	return restErr.Type
}

func Test_Resource_ChatFiles(t *testing.T) {
	t.Run("reading follows the chat's rules, refusals are not found", func(t *testing.T) {
		r, m := getInstance(t)
		in := adminUser(t, true)
		f := chatFile(t, otherUserID, &testMessageID)
		m.files.On("Get", mock.Anything, testFileID).Return(f, nil).Twice()
		m.chats.On("CheckFileAccess", mock.Anything, chats.ChatFile{
			Workspace: testWorkspaceID, Chat: testChatID, Message: &testMessageID, Uploader: &otherUserID,
		}, chats.Actor{User: in.User.ID(), WorkspaceAdmin: true}).Return(chats.ErrNoSuchFile).Once()

		_, err := r.HandleGetByID(t.Context(), files.GetInput{AuthenticatedWorkspaceUser: in, ID: testFileID})
		assert.Equal(t, resterrors.NotFound, restType(t, err))

		m.chats.On("CheckFileAccess", mock.Anything, mock.Anything, mock.Anything).Return(nil).Once()
		m.files.On("GetVariants", mock.Anything, testFileID).Return(nil, nil).Once()
		_, err = r.HandleGetByID(t.Context(), files.GetInput{AuthenticatedWorkspaceUser: in, ID: testFileID})
		require.NoError(t, err)
	})

	t.Run("only the uploader deletes a file not sent yet", func(t *testing.T) {
		r, m := getInstance(t)
		in := adminUser(t, true)
		m.files.On("Get", mock.Anything, testFileID).Return(chatFile(t, otherUserID, nil), nil).Once()
		_, err := r.HandleDelete(t.Context(), files.DeleteInput{AuthenticatedWorkspaceUser: in, ID: testFileID})
		assert.Equal(t, resterrors.NotFound, restType(t, err))

		m.files.On("Get", mock.Anything, testFileID).Return(chatFile(t, in.User.ID(), nil), nil).Once()
		m.files.On("Delete", mock.Anything, testFileID).Return(nil).Once()
		_, err = r.HandleDelete(t.Context(), files.DeleteInput{AuthenticatedWorkspaceUser: in, ID: testFileID})
		require.NoError(t, err)
	})

	t.Run("an attached file goes with its message", func(t *testing.T) {
		r, m := getInstance(t)
		in := adminUser(t, false)
		m.files.On("Get", mock.Anything, testFileID).Return(chatFile(t, in.User.ID(), &testMessageID), nil).Once()
		_, err := r.HandleDelete(t.Context(), files.DeleteInput{AuthenticatedWorkspaceUser: in, ID: testFileID})
		assert.Equal(t, resterrors.Conflict, restType(t, err))
	})

	t.Run("a file an edit removed from its message", func(t *testing.T) {
		r, m := getInstance(t)
		in := adminUser(t, false)
		f := removedFile(t, in.User.ID())
		m.files.On("Get", mock.Anything, testFileID).Return(f, nil).Twice()
		m.chats.On("CheckFileAccess", mock.Anything, chats.ChatFile{
			Workspace: testWorkspaceID, Chat: testChatID, Message: &testMessageID, Uploader: new(in.User.ID()),
			Removed: true,
		}, chats.Actor{User: in.User.ID()}).Return(chats.ErrNoSuchFile).Once()
		_, err := r.HandleGetByID(t.Context(), files.GetInput{AuthenticatedWorkspaceUser: in, ID: testFileID})
		assert.Equal(t, resterrors.NotFound, restType(t, err))

		m.files.On("Delete", mock.Anything, testFileID).Return(nil).Once()
		_, err = r.HandleDelete(t.Context(), files.DeleteInput{AuthenticatedWorkspaceUser: in, ID: testFileID})
		require.NoError(t, err)

		// Its uploader only.
		m.files.On("Get", mock.Anything, testFileID).Return(removedFile(t, otherUserID), nil).Once()
		_, err = r.HandleDelete(t.Context(), files.DeleteInput{AuthenticatedWorkspaceUser: in, ID: testFileID})
		assert.Equal(t, resterrors.NotFound, restType(t, err))
	})

	t.Run("registering for a chat needs its membership", func(t *testing.T) {
		r, m := getInstance(t)
		in := adminUser(t, false)
		m.chats.On("CheckUpload", mock.Anything, testWorkspaceID, testChatID, "image/png", chats.Actor{User: in.User.ID()}).
			Return(chats.ErrNotMember).
			Once()
		_, err := r.HandlePost(t.Context(), files.PostInput{
			AuthenticatedWorkspaceUser: in, Name: "a.png", MimeType: "image/png", Size: 3, Chat: &testChatID,
		})
		assert.Equal(t, resterrors.InvalidRequest, restType(t, err))
	})

	t.Run("a private chat only takes encrypted files", func(t *testing.T) {
		r, m := getInstance(t)
		in := adminUser(t, false)
		m.chats.On("CheckUpload", mock.Anything, testWorkspaceID, testChatID, "image/png", mock.Anything).
			Return(chats.ErrEncryptedOnly).Once()
		_, err := r.HandlePost(t.Context(), files.PostInput{
			AuthenticatedWorkspaceUser: in, Name: "a.png", MimeType: "image/png", Size: 3, Chat: &testChatID,
		})
		assert.Equal(t, resterrors.InvalidRequest, restType(t, err))
	})

	t.Run("a file registered for a chat is scoped to it", func(t *testing.T) {
		r, m := getInstance(t)
		in := adminUser(t, false)
		m.chats.On("CheckUpload", mock.Anything, testWorkspaceID, testChatID, "image/png", mock.Anything).
			Return(nil).
			Once()
		m.files.On("Create", mock.Anything, mock.MatchedBy(func(p filesPkg.CreateParams) bool {
			return p.Chat != nil && *p.Chat == testChatID
		})).Return(chatFile(t, in.User.ID(), nil), nil).Once()
		_, err := r.HandlePost(t.Context(), files.PostInput{
			AuthenticatedWorkspaceUser: in, Name: "a.png", MimeType: "image/png", Size: 3, Chat: &testChatID,
		})
		require.NoError(t, err)
	})
}
