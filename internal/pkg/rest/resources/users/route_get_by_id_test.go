package users_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest/resources/users"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	usersPkg "busypeople.tech/server/internal/pkg/users"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	usersMocks "busypeople.tech/server/testhelpers/mocks/internals/users"
)

func mockUserOutput(t *testing.T) *usersMocks.User {
	t.Helper()

	userID := types.NewIDV7Random()
	usr := usersMocks.NewUser(t)
	usr.On("ID").Return(userID).Maybe()
	usr.On("Email").Return("alice@example.com").Maybe()
	usr.On("InstanceAdmin").Return(false).Maybe()
	usr.On("Bot").Return(false).Maybe()
	usr.On("Active").Return(true).Maybe()
	usr.On("HasPassword").Return(false).Maybe()
	usr.On("CreatedAt").Return(testhelpers.GetTestUser(t).CreatedAt()).Maybe()
	usr.On("UpdatedAt").Return(testhelpers.GetTestUser(t).UpdatedAt()).Maybe()
	usr.On("Locale").Return(i18n.DefaultLocale).Maybe()
	usr.On("TimeZone").Return((*string)(nil)).Maybe()
	return usr
}

func Test_Resource_HandleGetByID(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)

		usr := testhelpers.GetTestUser(t)

		m.users.On("Get", mock.Anything, usr.ID(), mock.Anything).
			Return(usr, nil).Once()

		resp, err := r.HandleGetByID(t.Context(), users.GetByIDInput{
			ID: usr.ID(),
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(users.UserOutput)
		require.True(t, ok)
		assert.Equal(t, usr.ID(), out.ID)
		assert.Equal(t, usr.Email(), out.Email)
	})

	t.Run("not found", func(t *testing.T) {
		r, m := getInstance(t)

		userID := types.NewIDV7Random()

		m.users.On("Get", mock.Anything, userID, mock.Anything).
			Return(nil, usersPkg.ErrNoSuchUser).Once()

		_, err := r.HandleGetByID(t.Context(), users.GetByIDInput{
			ID: userID,
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("database error", func(t *testing.T) {
		r, m := getInstance(t)

		userID := types.NewIDV7Random()

		m.users.On("Get", mock.Anything, userID, mock.Anything).
			Return(nil, db.ErrDB).Once()

		_, err := r.HandleGetByID(t.Context(), users.GetByIDInput{
			ID: userID,
		})
		require.ErrorIs(t, err, db.ErrDB)
	})

	t.Run("happy path with details", func(t *testing.T) {
		r, m := getInstance(t)

		usr := mockUserOutput(t)
		ws := testhelpers.GetTestWorkspace(t)

		m.users.On("Get", mock.Anything, usr.ID(), mock.Anything).
			Return(usr, nil).Once()
		m.workspaces.On("GetUserWorkspaces", mock.Anything, usr.ID(), mock.Anything).
			Return([]wsPkg.Workspace{ws}, nil).Once()
		usr.On("GetAllNames", mock.Anything, mock.Anything).
			Return(map[types.NullIDV7]usersPkg.Names{
				{}:          {FirstName: new("Alice")},
				ws.NullID(): {FirstName: new("Al")},
			}, nil).Once()
		m.mfa.On("HasFactor", mock.Anything, usr.ID()).Return(true, nil).Once()

		resp, err := r.HandleGetByID(t.Context(), users.GetByIDInput{
			ID:      usr.ID(),
			Details: true,
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(users.UserDetailsOutput)
		require.True(t, ok)
		assert.Equal(t, usr.ID(), out.ID)
		assert.Equal(t, map[string]string{ws.ID().String(): ws.Slug()}, out.Workspaces)
		assert.Equal(t, map[string]users.UserNamesOutput{
			"":               {FirstName: "Alice"},
			ws.ID().String(): {FirstName: "Al"},
		}, out.Names)
		assert.True(t, out.MFAEnabled)
	})

	t.Run("details with workspaces error", func(t *testing.T) {
		r, m := getInstance(t)

		usr := mockUserOutput(t)

		m.users.On("Get", mock.Anything, usr.ID(), mock.Anything).
			Return(usr, nil).Once()
		m.workspaces.On("GetUserWorkspaces", mock.Anything, usr.ID(), mock.Anything).
			Return(nil, errors.New("ws error")).Once()
		usr.On("GetAllNames", mock.Anything, mock.Anything).
			Return(map[types.NullIDV7]usersPkg.Names{}, nil).Maybe()

		_, err := r.HandleGetByID(t.Context(), users.GetByIDInput{
			ID:      usr.ID(),
			Details: true,
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to get user workspaces")
	})

	t.Run("details with names error", func(t *testing.T) {
		r, m := getInstance(t)

		usr := mockUserOutput(t)
		ws := testhelpers.GetTestWorkspace(t)

		m.users.On("Get", mock.Anything, usr.ID(), mock.Anything).
			Return(usr, nil).Once()
		m.workspaces.On("GetUserWorkspaces", mock.Anything, usr.ID(), mock.Anything).
			Return([]wsPkg.Workspace{ws}, nil).Once()
		usr.On("GetAllNames", mock.Anything, mock.Anything).
			Return(nil, errors.New("names error")).Once()

		_, err := r.HandleGetByID(t.Context(), users.GetByIDInput{
			ID:      usr.ID(),
			Details: true,
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to get user names")
	})
}
