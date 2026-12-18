package sessions_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	authPkg "busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/rest/resources/sessions"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandlePatch(t *testing.T) {
	patchInput := func(t *testing.T, name string) sessions.PatchInput {
		t.Helper()
		return sessions.PatchInput{
			Session: *testhelpers.GetTestSession(t),
			User:    testhelpers.GetTestUser(t),
			Name:    name,
		}
	}

	t.Run("names the current session", func(t *testing.T) {
		r, m := getInstance(t)
		in := patchInput(t, "Work laptop")
		named := in.Session
		named.Name = db.FromString("Work laptop")

		m.auth.On("RenameSession", mock.Anything, in.Session.ID, "Work laptop").Return(&named, nil).Once()
		m.signin.On("MethodName", mock.Anything, mock.Anything).Return("", false).Maybe()

		resp, err := r.HandlePatch(authctx.WithToken(t.Context(), "test-jwt-token"), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		out, ok := resp.Response.(sessions.GetOutput)
		require.True(t, ok)
		assert.Equal(t, in.Session.ID, out.Session.ID)
		assert.Equal(t, new("Work laptop"), out.Session.Name)
		assert.Equal(t, "test-jwt-token", out.Session.Token)
		assert.Equal(t, in.User.ID(), out.User.ID)
	})

	t.Run("an empty name clears it", func(t *testing.T) {
		r, m := getInstance(t)
		in := patchInput(t, "")
		cleared := in.Session

		m.auth.On("RenameSession", mock.Anything, in.Session.ID, "").Return(&cleared, nil).Once()
		m.signin.On("MethodName", mock.Anything, mock.Anything).Return("", false).Maybe()

		resp, err := r.HandlePatch(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(sessions.GetOutput)
		require.True(t, ok)
		assert.Nil(t, out.Session.Name)
	})

	t.Run("an ended session", func(t *testing.T) {
		r, m := getInstance(t)
		in := patchInput(t, "Phone")

		m.auth.On("RenameSession", mock.Anything, in.Session.ID, "Phone").
			Return(nil, authPkg.ErrSessionNotFound).Once()

		_, err := r.HandlePatch(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.BadAuthentication, restErr.Type)
	})
}
