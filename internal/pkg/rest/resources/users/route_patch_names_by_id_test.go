package users_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/resources/users"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	usersPkg "busypeople.tech/server/internal/pkg/users"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	usersMocks "busypeople.tech/server/testhelpers/mocks/internals/users"
)

func Test_Resource_HandlePatchNamesByID(t *testing.T) {
	t.Run("happy path instance names", func(t *testing.T) {
		r, m := getInstance(t)

		userID := types.NewIDV7Random()
		usr := usersMocks.NewUser(t)
		usr.On("ID").Return(userID).Maybe()

		m.users.On("Get", mock.Anything, userID, mock.Anything).
			Return(usr, nil).Once()
		usr.On("SetNames", mock.Anything, types.NullIDV7{}, usersPkg.Names{
			FirstName: new("Alice"),
			LastName:  new("Smith"),
		}, mock.Anything).Return(usersPkg.Names{
			FirstName: new("Alice"),
			LastName:  new("Smith"),
		}, nil).Once()

		resp, err := r.HandlePatchNamesByID(t.Context(), users.PatchNamesByIDInput{
			ID:        userID,
			Workspace: types.NullIDV7{},
			FirstName: new("Alice"),
			LastName:  new("Smith"),
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(users.UserNamesOutput)
		require.True(t, ok)
		assert.Equal(t, "Alice", out.FirstName)
		assert.Equal(t, "Smith", out.LastName)
	})

	t.Run("happy path workspace names", func(t *testing.T) {
		r, m := getInstance(t)

		userID := types.NewIDV7Random()
		usr := usersMocks.NewUser(t)
		usr.On("ID").Return(userID).Maybe()

		wsID := types.NewIDV7Random()
		wsNullID := types.NewNullIDV7FromIDV7(&wsID)

		m.users.On("Get", mock.Anything, userID, mock.Anything).
			Return(usr, nil).Once()
		m.workspaces.On("IsMember", mock.Anything, wsID, userID, mock.Anything).
			Return(true, nil).Once()
		m.workspaces.On("CheckNamesUsed", mock.Anything, wsID, wsPkg.MemberNames{NickName: new("bob")}).
			Return(nil).Once()
		usr.On("SetNames", mock.Anything, wsNullID, usersPkg.Names{
			NickName: new("bob"),
		}, mock.Anything).Return(usersPkg.Names{
			NickName: new("bob"),
		}, nil).Once()

		resp, err := r.HandlePatchNamesByID(t.Context(), users.PatchNamesByIDInput{
			ID:        userID,
			Workspace: wsNullID,
			NickName:  new("bob"),
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(users.UserNamesOutput)
		require.True(t, ok)
		assert.Equal(t, "bob", out.NickName)
	})

	t.Run("a nickname the workspace does not use is refused", func(t *testing.T) {
		r, m := getInstance(t)
		userID, wsID := types.NewIDV7Random(), types.NewIDV7Random()
		usr := usersMocks.NewUser(t)
		m.users.On("Get", mock.Anything, userID, mock.Anything).Return(usr, nil).Once()
		m.workspaces.On("IsMember", mock.Anything, wsID, userID, mock.Anything).Return(true, nil).Once()
		m.workspaces.On("CheckNamesUsed", mock.Anything, wsID, mock.Anything).
			Return(&wsPkg.MemberNameError{Field: "nickname", Disabled: true}).Once()

		_, err := r.HandlePatchNamesByID(t.Context(), users.PatchNamesByIDInput{
			ID: userID, Workspace: types.NewNullIDV7FromIDV7(&wsID), NickName: new("bob"),
		})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		assert.Contains(t, restErr.Fields, "nickname")
	})

	t.Run("workspace not member", func(t *testing.T) {
		r, m := getInstance(t)

		userID := types.NewIDV7Random()
		usr := usersMocks.NewUser(t)
		usr.On("ID").Return(userID).Maybe()

		wsID := types.NewIDV7Random()
		wsNullID := types.NewNullIDV7FromIDV7(&wsID)

		m.users.On("Get", mock.Anything, userID, mock.Anything).
			Return(usr, nil).Once()
		m.workspaces.On("IsMember", mock.Anything, wsID, userID, mock.Anything).
			Return(false, nil).Once()

		_, err := r.HandlePatchNamesByID(t.Context(), users.PatchNamesByIDInput{
			ID:        userID,
			Workspace: wsNullID,
			FirstName: new("Alice"),
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("user not found", func(t *testing.T) {
		r, m := getInstance(t)

		userID := types.NewIDV7Random()

		m.users.On("Get", mock.Anything, userID, mock.Anything).
			Return(nil, usersPkg.ErrNoSuchUser).Once()

		_, err := r.HandlePatchNamesByID(t.Context(), users.PatchNamesByIDInput{
			ID:        userID,
			FirstName: new("Alice"),
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("set names error", func(t *testing.T) {
		r, m := getInstance(t)

		userID := types.NewIDV7Random()
		usr := usersMocks.NewUser(t)
		usr.On("ID").Return(userID).Maybe()

		m.users.On("Get", mock.Anything, userID, mock.Anything).
			Return(usr, nil).Once()
		usr.On("SetNames", mock.Anything, types.NullIDV7{}, mock.Anything, mock.Anything).
			Return(usersPkg.Names{}, errors.New("upsert failed")).Once()

		_, err := r.HandlePatchNamesByID(t.Context(), users.PatchNamesByIDInput{
			ID:        userID,
			FirstName: new("Alice"),
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to update user names")
	})
}
