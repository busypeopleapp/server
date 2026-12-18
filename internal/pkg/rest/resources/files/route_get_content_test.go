package files_test

import (
	"io"
	"strings"
	"testing"

	"github.com/go-http-utils/headers"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	filesPkg "busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/rest/resources/files"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
)

func contentInput(t testing.TB) files.GetContentInput {
	t.Helper()

	return files.GetContentInput{
		AuthenticatedWorkspaceUser: wsUser(t),
		ID:                         testFileID,
	}
}

func Test_Resource_HandleGetContent(t *testing.T) {
	t.Run("streams the bytes with their media type", func(t *testing.T) {
		r, m := getInstance(t)

		f := readyFile(t, testWorkspaceID)
		body := io.NopCloser(strings.NewReader("%PDF-1.4 body"))

		m.files.On("Get", mock.Anything, testFileID).Return(f, nil).Once()
		m.files.On("GetContent", mock.Anything, f).Return(body, nil).Once()

		resp, err := r.HandleGetContent(t.Context(), contentInput(t))
		require.NoError(t, err)

		require.NotNil(t, resp.Body)
		assert.Equal(t, "application/pdf", resp.ContentType)
		assert.Equal(t, int64(14), resp.ContentLength)

		got, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, "%PDF-1.4 body", string(got))
		require.NoError(t, resp.Body.Close())
	})

	t.Run("a PDF is forced to download rather than rendered", func(t *testing.T) {
		r, m := getInstance(t)

		f := readyFile(t, testWorkspaceID)
		m.files.On("Get", mock.Anything, testFileID).Return(f, nil).Once()
		m.files.On("GetContent", mock.Anything, f).
			Return(io.NopCloser(strings.NewReader("x")), nil).Once()

		resp, err := r.HandleGetContent(t.Context(), contentInput(t))
		require.NoError(t, err)

		disposition := resp.Headers.Get(headers.ContentDisposition)
		assert.True(t, strings.HasPrefix(disposition, "attachment;"), disposition)
		assert.Contains(t, disposition, "filename*=UTF-8''report.pdf")
	})

	t.Run("a file from another workspace reads as missing", func(t *testing.T) {
		r, m := getInstance(t)

		// The row exists, but not for this caller's workspace. Saying
		// "forbidden" here would confirm the identifier is live.
		m.files.On("Get", mock.Anything, testFileID).
			Return(readyFile(t, otherWorkspaceID), nil).Once()

		_, err := r.HandleGetContent(t.Context(), contentInput(t))
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("a file still awaiting its content is a conflict", func(t *testing.T) {
		r, m := getInstance(t)

		f := pendingFile(t, testWorkspaceID)
		m.files.On("Get", mock.Anything, testFileID).Return(f, nil).Once()
		m.files.On("GetContent", mock.Anything, f).
			Return(nil, filesPkg.ErrNotReady).Once()

		_, err := r.HandleGetContent(t.Context(), contentInput(t))
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Conflict, restErr.Type)
	})

	t.Run("an unknown file is not found", func(t *testing.T) {
		r, m := getInstance(t)

		m.files.On("Get", mock.Anything, testFileID).
			Return(nil, filesPkg.ErrNoSuchFile).Once()

		_, err := r.HandleGetContent(t.Context(), contentInput(t))
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})
}
