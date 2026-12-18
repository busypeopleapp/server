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

func Test_Resource_HandlePutUpload(t *testing.T) {
	t.Run("streams the request body through the link's token", func(t *testing.T) {
		r, m := getInstance(t)

		req := httptest.NewRequest(http.MethodPut, "/files/uploads/tok", strings.NewReader("%PDF-1.4 body"))
		ctx := route.WithRequest(t.Context(), req)

		m.files.On("UploadWithToken", mock.Anything, "tok", mock.Anything).
			Return(readyFile(t, testWorkspaceID), nil).Once()
		m.files.On("GetVariants", mock.Anything, testFileID).
			Return(nil, nil).Once()

		resp, err := r.HandlePutUpload(ctx, files.PutUploadInput{Token: "tok"})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		_, ok := resp.Response.(files.FileOutput)
		assert.True(t, ok)
	})

	for name, tc := range map[string]struct {
		err  error
		want resterrors.ErrorType
	}{
		"an invalid or expired token is not found":   {filesPkg.ErrInvalidUploadToken, resterrors.NotFound},
		"a second upload is a conflict":              {filesPkg.ErrNotPending, resterrors.Conflict},
		"a body past the declared size is too large": {filesPkg.ErrTooLarge, resterrors.PayloadTooLarge},
	} {
		t.Run(name, func(t *testing.T) {
			r, m := getInstance(t)

			req := httptest.NewRequest(http.MethodPut, "/files/uploads/tok", strings.NewReader("x"))
			ctx := route.WithRequest(t.Context(), req)

			m.files.On("UploadWithToken", mock.Anything, "tok", mock.Anything).Return(nil, tc.err).Once()

			_, err := r.HandlePutUpload(ctx, files.PutUploadInput{Token: "tok"})
			var restErr *resterrors.Error
			require.ErrorAs(t, err, &restErr)
			assert.Equal(t, tc.want, restErr.Type)
		})
	}
}
