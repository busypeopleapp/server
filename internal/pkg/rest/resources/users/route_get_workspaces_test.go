package users_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/resources/users"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	usersMocks "busypeople.tech/server/testhelpers/mocks/internals/users"
)

func Test_Resource_HandleGetWorkspaces(t *testing.T) {
	t.Run("own memberships, with the workspaces' details", func(t *testing.T) {
		r, m := getInstance(t)

		me := caller(t, false)
		ws := testhelpers.GetTestWorkspace(t)
		gone := types.NewIDV7Random()
		since := time.Now()

		m.workspaces.On("GetUserWorkspaceMemberships", mock.Anything, me.ID(), mock.Anything).
			Return([]wsPkg.WorkspaceMembership{
				{ID: ws.ID(), Slug: "test-slug", IsAdmin: true, Since: since},
				// Deleted between the two reads: listed without details.
				{ID: gone, Slug: "gone", Since: since},
			}, nil).Once()
		m.workspaces.On("GetUserWorkspaces", mock.Anything, me.ID(), mock.Anything).
			Return([]wsPkg.Workspace{ws}, nil).Once()

		resp, err := r.HandleGetWorkspaces(t.Context(), users.GetWorkspacesInput{
			AuthenticatedUser: authenticated(me),
			UserID:            me.ID(),
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(users.UserWorkspaceMembershipsOutput)
		require.True(t, ok)
		require.Len(t, out.List, 2)
		assert.Equal(t, users.UserWorkspaceMembershipOutput{
			ID:      ws.ID(),
			Slug:    "test-slug",
			Name:    "Test Workspace",
			URL:     "test-slug.example.com",
			State:   "active",
			IsAdmin: true,
			Since:   since,
		}, out.List[0])
		assert.Equal(t, users.UserWorkspaceMembershipOutput{ID: gone, Slug: "gone", Since: since}, out.List[1])
	})

	t.Run("an instance admin reads anyone's", func(t *testing.T) {
		r, m := getInstance(t)

		userID := types.NewIDV7Random()

		m.workspaces.On("GetUserWorkspaceMemberships", mock.Anything, userID, mock.Anything).
			Return([]wsPkg.WorkspaceMembership{}, nil).Once()
		m.workspaces.On("GetUserWorkspaces", mock.Anything, userID, mock.Anything).
			Return([]wsPkg.Workspace{}, nil).Once()

		resp, err := r.HandleGetWorkspaces(t.Context(), users.GetWorkspacesInput{
			AuthenticatedUser: authenticated(caller(t, true)),
			UserID:            userID,
		})
		require.NoError(t, err)
		out, ok := resp.Response.(users.UserWorkspaceMembershipsOutput)
		require.True(t, ok)
		assert.Empty(t, out.List)
	})

	t.Run("another user's is forbidden", func(t *testing.T) {
		r, _ := getInstance(t)

		_, err := r.HandleGetWorkspaces(t.Context(), users.GetWorkspacesInput{
			AuthenticatedUser: authenticated(caller(t, false)),
			UserID:            types.NewIDV7Random(),
		})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Forbidden, restErr.Type)
	})

	t.Run("memberships database error", func(t *testing.T) {
		r, m := getInstance(t)

		me := caller(t, false)
		m.workspaces.On("GetUserWorkspaceMemberships", mock.Anything, me.ID(), mock.Anything).
			Return(nil, db.ErrDB).Once()

		_, err := r.HandleGetWorkspaces(t.Context(), users.GetWorkspacesInput{
			AuthenticatedUser: authenticated(me),
			UserID:            me.ID(),
		})
		require.ErrorContains(t, err, "failed to get user workspaces")
	})

	t.Run("workspaces database error", func(t *testing.T) {
		r, m := getInstance(t)

		me := caller(t, false)
		m.workspaces.On("GetUserWorkspaceMemberships", mock.Anything, me.ID(), mock.Anything).
			Return([]wsPkg.WorkspaceMembership{}, nil).Once()
		m.workspaces.On("GetUserWorkspaces", mock.Anything, me.ID(), mock.Anything).
			Return(nil, db.ErrDB).Once()

		_, err := r.HandleGetWorkspaces(t.Context(), users.GetWorkspacesInput{
			AuthenticatedUser: authenticated(me),
			UserID:            me.ID(),
		})
		require.ErrorContains(t, err, "failed to get user workspaces")
	})
}

// caller is the signed-in user of a request, an instance admin or not.
func caller(t *testing.T, instanceAdmin bool) *usersMocks.User {
	t.Helper()
	usr := usersMocks.NewUser(t)
	usr.On("ID").Return(types.NewIDV7Random()).Maybe()
	usr.On("InstanceAdmin").Return(instanceAdmin).Maybe()
	return usr
}

func authenticated(usr *usersMocks.User) auth.AuthenticatedUser {
	return auth.AuthenticatedUser{User: usr}
}
