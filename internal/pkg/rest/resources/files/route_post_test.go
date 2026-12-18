package files_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	filesPkg "busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/rest/resources/files"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
)

// postInput builds a registration input as the generated parser would:
// the workspace middleware has resolved the workspace, and the auth
// middleware has put an authenticated user on the input.
func postInput(t testing.TB) files.PostInput {
	t.Helper()

	return files.PostInput{
		AuthenticatedWorkspaceUser: wsUser(t),
		Name:                       "report.pdf",
		MimeType:                   "application/pdf",
		Size:                       1024,
	}
}

func Test_Resource_HandlePost(t *testing.T) {
	t.Run("returns the pending file with its announced size", func(t *testing.T) {
		r, m := getInstance(t)

		m.files.On("Create", mock.Anything, mock.AnythingOfType("files.CreateParams")).
			Return(pendingFile(t, testWorkspaceID), nil).Once()

		resp, err := r.HandlePost(t.Context(), postInput(t))
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)

		out, ok := resp.Response.(files.FileOutput)
		require.True(t, ok)
		assert.Equal(t, testFileID, out.ID)
		// A pending file reports what the quota reserved, not the zero
		// it currently occupies.
		assert.Equal(t, uint64(1024), out.Size)
		assert.Empty(t, out.ContentHash)
		assert.Empty(t, out.Variants)
	})

	for name, tc := range map[string]struct {
		domainErr error
		want      resterrors.ErrorType
	}{
		"quota":            {filesPkg.ErrQuota, resterrors.PlanQuota},
		"too large":        {filesPkg.ErrTooLarge, resterrors.PayloadTooLarge},
		"unsupported type": {filesPkg.ErrUnsupportedMIME, resterrors.UnsupportedMediaType},
		"invalid name":     {filesPkg.ErrNameInvalid, resterrors.InvalidRequest},
		"no storage":       {filesPkg.ErrNoStorage, resterrors.NoStorage},
	} {
		t.Run(name+" maps to its REST error", func(t *testing.T) {
			r, m := getInstance(t)

			m.files.On("Create", mock.Anything, mock.AnythingOfType("files.CreateParams")).
				Return(nil, tc.domainErr).Once()

			_, err := r.HandlePost(t.Context(), postInput(t))
			require.Error(t, err)

			var restErr *resterrors.Error
			require.ErrorAs(t, err, &restErr)
			assert.Equal(t, tc.want, restErr.Type)
		})
	}
}
