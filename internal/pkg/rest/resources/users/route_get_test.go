package users_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/rest/resources/users"
	usersPkg "busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandleGet(t *testing.T) {
	t.Run("happy path no filters", func(t *testing.T) {
		r, m := getInstance(t)

		usr1 := testhelpers.GetTestUser(t)
		usr2 := testhelpers.GetTestUser(t, types.NewIDV7Random())

		m.users.On("List", mock.Anything, usersPkg.ListParams{}, mock.Anything).
			Return([]usersPkg.User{usr1, usr2}, int64(2), nil).Once()

		resp, err := r.HandleGet(t.Context(), users.GetInput{})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(users.UsersOutput)
		require.True(t, ok)
		assert.Len(t, out.List, 2)
	})

	t.Run("happy path with email filter", func(t *testing.T) {
		r, m := getInstance(t)

		usr := testhelpers.GetTestUser(t)
		email := "foo@bar.com"

		m.users.On("List", mock.Anything, usersPkg.ListParams{Email: &email}, mock.Anything).
			Return([]usersPkg.User{usr}, int64(1), nil).Once()

		resp, err := r.HandleGet(t.Context(), users.GetInput{
			Email: "foo@bar.com",
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(users.UsersOutput)
		require.True(t, ok)
		assert.Len(t, out.List, 1)
		assert.Equal(t, "foo@bar.com", out.List[0].Email)
	})

	t.Run("happy path with workspace filter", func(t *testing.T) {
		r, m := getInstance(t)

		usr := testhelpers.GetTestUser(t)
		wsID := types.NewIDV7Random()

		m.users.On("List", mock.Anything, usersPkg.ListParams{
			Workspace: types.NewNullIDV7FromIDV7(&wsID),
		}, mock.Anything).
			Return([]usersPkg.User{usr}, int64(1), nil).Once()

		resp, err := r.HandleGet(t.Context(), users.GetInput{
			Workspace: types.NewNullIDV7FromIDV7(&wsID),
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(users.UsersOutput)
		require.True(t, ok)
		assert.Len(t, out.List, 1)
	})

	t.Run("empty result", func(t *testing.T) {
		r, m := getInstance(t)

		m.users.On("List", mock.Anything, usersPkg.ListParams{}, mock.Anything).
			Return([]usersPkg.User{}, int64(0), nil).Once()

		resp, err := r.HandleGet(t.Context(), users.GetInput{})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(users.UsersOutput)
		require.True(t, ok)
		assert.Empty(t, out.List)
	})

	t.Run("database error", func(t *testing.T) {
		r, m := getInstance(t)

		m.users.On("List", mock.Anything, usersPkg.ListParams{}, mock.Anything).
			Return(nil, int64(0), db.ErrDB).Once()

		_, err := r.HandleGet(t.Context(), users.GetInput{})
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to search users")
	})

	t.Run("output fields", func(t *testing.T) {
		r, m := getInstance(t)

		usr := testhelpers.GetTestUser(t)

		m.users.On("List", mock.Anything, usersPkg.ListParams{}, mock.Anything).
			Return([]usersPkg.User{usr}, int64(1), nil).Once()

		resp, err := r.HandleGet(t.Context(), users.GetInput{})
		require.NoError(t, err)

		out, ok := resp.Response.(users.UsersOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		assert.Equal(t, "foo@bar.com", out.List[0].Email)
		assert.True(t, out.List[0].Active)
		assert.False(t, out.List[0].InstanceAdmin)
		assert.True(t, out.List[0].HasPassword)
	})
}
