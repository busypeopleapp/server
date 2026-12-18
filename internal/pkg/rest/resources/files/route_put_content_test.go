package files_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	filesPkg "busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/rest/resources/files"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

func putContentInput(t testing.TB) files.PutContentInput {
	t.Helper()

	return files.PutContentInput{
		AuthenticatedWorkspaceUser: wsUser(t),
		ID:                         testFileID,
	}
}

func Test_Resource_HandlePutContent(t *testing.T) {
	t.Run("streams the request body into the domain", func(t *testing.T) {
		r, m := getInstance(t)

		req := httptest.NewRequest(http.MethodPut, "/files/x/content", strings.NewReader("%PDF-1.4 body"))
		ctx := route.WithRequest(t.Context(), req)

		m.files.On("Get", mock.Anything, testFileID).
			Return(pendingFile(t, testWorkspaceID), nil).Once()
		m.files.On("Upload", mock.Anything, testFileID, mock.Anything).
			Return(readyFile(t, testWorkspaceID), nil).Once()
		m.files.On("GetVariants", mock.Anything, testFileID).
			Return(nil, nil).Once()

		resp, err := r.HandlePutContent(ctx, putContentInput(t))
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(files.FileOutput)
		require.True(t, ok)
		assert.Equal(t, uint64(14), out.Size)
		assert.Equal(t, "deadbeef", out.ContentHash)
	})

	t.Run("a second upload is a conflict", func(t *testing.T) {
		r, m := getInstance(t)

		req := httptest.NewRequest(http.MethodPut, "/files/x/content", strings.NewReader("more"))
		ctx := route.WithRequest(t.Context(), req)

		m.files.On("Get", mock.Anything, testFileID).
			Return(readyFile(t, testWorkspaceID), nil).Once()
		m.files.On("Upload", mock.Anything, testFileID, mock.Anything).
			Return(nil, filesPkg.ErrNotPending).Once()

		_, err := r.HandlePutContent(ctx, putContentInput(t))
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Conflict, restErr.Type)
	})

	t.Run("content contradicting its declaration is refused", func(t *testing.T) {
		r, m := getInstance(t)

		req := httptest.NewRequest(http.MethodPut, "/files/x/content", strings.NewReader("<html>"))
		ctx := route.WithRequest(t.Context(), req)

		m.files.On("Get", mock.Anything, testFileID).
			Return(pendingFile(t, testWorkspaceID), nil).Once()
		m.files.On("Upload", mock.Anything, testFileID, mock.Anything).
			Return(nil, filesPkg.ErrContentMismatch).Once()

		_, err := r.HandlePutContent(ctx, putContentInput(t))
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.UnsupportedMediaType, restErr.Type)
	})

	t.Run("uploading into another workspace reads as missing", func(t *testing.T) {
		r, m := getInstance(t)

		req := httptest.NewRequest(http.MethodPut, "/files/x/content", strings.NewReader("x"))
		ctx := route.WithRequest(t.Context(), req)

		m.files.On("Get", mock.Anything, testFileID).
			Return(pendingFile(t, otherWorkspaceID), nil).Once()

		_, err := r.HandlePutContent(ctx, putContentInput(t))
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})
}
