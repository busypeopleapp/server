package sessions_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/rest/resources/sessions"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandleGet(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		r, _ := getInstance(t)

		usr := testhelpers.GetTestUser(t)
		sess := testhelpers.GetTestSession(t)
		token := "test-jwt-token"

		ctx := t.Context()
		ctx = authctx.WithToken(ctx, token)
		ctx = authctx.WithSession(ctx, sess)
		ctx = authctx.WithUser(ctx, usr)

		resp, err := r.HandleGet(ctx, sessions.GetInput{})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(sessions.GetOutput)
		require.True(t, ok)

		assert.Equal(t, sess.ID, out.Session.ID)
		assert.Equal(t, token, out.Session.Token)
		assert.Equal(t, sess.Expiration, out.Session.Expire)

		assert.Equal(t, usr.ID(), out.User.ID)
		assert.Equal(t, usr.Email(), out.User.Email)
		assert.Equal(t, usr.InstanceAdmin(), out.User.InstanceAdmin)
		assert.Equal(t, usr.Active(), out.User.Active)
		assert.Equal(t, usr.HasPassword(), out.User.HasPassword)
	})

	t.Run("happy path without workspace", func(t *testing.T) {
		r, _ := getInstance(t)

		usr := testhelpers.GetTestUser(t)
		sess := testhelpers.GetTestAdminSession(t) // session without workspace
		token := "test-jwt-token"

		ctx := t.Context()
		ctx = authctx.WithToken(ctx, token)
		ctx = authctx.WithSession(ctx, sess)
		ctx = authctx.WithUser(ctx, usr)

		resp, err := r.HandleGet(ctx, sessions.GetInput{})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(sessions.GetOutput)
		require.True(t, ok)

		assert.Nil(t, out.Session.Workspace)
	})

	t.Run("no token", func(t *testing.T) {
		r, _ := getInstance(t)

		usr := testhelpers.GetTestUser(t)
		sess := testhelpers.GetTestSession(t)

		ctx := t.Context()
		ctx = authctx.WithSession(ctx, sess)
		ctx = authctx.WithUser(ctx, usr)

		_, err := r.HandleGet(ctx, sessions.GetInput{})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.BadAuthentication, restErr.Type)
	})

	t.Run("no session", func(t *testing.T) {
		r, _ := getInstance(t)

		usr := testhelpers.GetTestUser(t)

		ctx := t.Context()
		ctx = authctx.WithToken(ctx, "test-jwt-token")
		ctx = authctx.WithUser(ctx, usr)

		_, err := r.HandleGet(ctx, sessions.GetInput{})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.BadAuthentication, restErr.Type)
	})

	t.Run("no user", func(t *testing.T) {
		r, _ := getInstance(t)

		sess := testhelpers.GetTestSession(t)

		ctx := t.Context()
		ctx = authctx.WithToken(ctx, "test-jwt-token")
		ctx = authctx.WithSession(ctx, sess)

		_, err := r.HandleGet(ctx, sessions.GetInput{})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.BadAuthentication, restErr.Type)
	})

	t.Run("empty context", func(t *testing.T) {
		r, _ := getInstance(t)

		_, err := r.HandleGet(t.Context(), sessions.GetInput{})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.BadAuthentication, restErr.Type)
	})
}
