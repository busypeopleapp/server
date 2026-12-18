package users_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	authPkg "busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/resources/users"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	usersPkg "busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandlePatchByID(t *testing.T) {
	t.Run("deactivating ends the sessions", func(t *testing.T) {
		r, m := getInstance(t)

		usr := testhelpers.GetTestUser(t)

		m.users.On("Update", mock.Anything, m.auth, usr.ID(), usersPkg.UpdateParams{
			Active: new(false),
		}, mock.Anything).Return(usr, nil).Once()
		m.auth.On("EndOtherSessions", mock.Anything, usr.ID(), types.NullIDV7{}, authPkg.EndReasonAccountDeactivated).
			Return([]types.IDV7{types.NewIDV7Random()}, nil).Once()

		resp, err := r.HandlePatchByID(t.Context(), users.PatchByIDInput{
			ID:     usr.ID(),
			Active: new(false),
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(users.UserOutput)
		require.True(t, ok)
		assert.Equal(t, usr.ID(), out.ID)
	})

	t.Run("happy path update instance admin", func(t *testing.T) {
		r, m := getInstance(t)

		usr := testhelpers.GetTestUser(t)

		m.users.On("Update", mock.Anything, m.auth, usr.ID(), usersPkg.UpdateParams{
			InstanceAdmin: new(true),
		}, mock.Anything).Return(usr, nil).Once()

		resp, err := r.HandlePatchByID(t.Context(), users.PatchByIDInput{
			ID:            usr.ID(),
			InstanceAdmin: new(true),
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("happy path update locale", func(t *testing.T) {
		r, m := getInstance(t)

		usr := testhelpers.GetTestUser(t)
		locale := repository.LocaleEnUS

		m.users.On("Update", mock.Anything, m.auth, usr.ID(), usersPkg.UpdateParams{
			Locale: &locale,
		}, mock.Anything).Return(usr, nil).Once()

		resp, err := r.HandlePatchByID(t.Context(), users.PatchByIDInput{
			ID:     usr.ID(),
			Locale: &locale,
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("not found", func(t *testing.T) {
		r, m := getInstance(t)

		userID := types.NewIDV7Random()

		m.users.On("Update", mock.Anything, m.auth, userID, usersPkg.UpdateParams{
			Active: new(true),
		}, mock.Anything).Return(nil, usersPkg.ErrNoSuchUser).Once()

		_, err := r.HandlePatchByID(t.Context(), users.PatchByIDInput{
			ID:     userID,
			Active: new(true),
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("invalid password", func(t *testing.T) {
		r, m := getInstance(t)

		userID := types.NewIDV7Random()

		m.users.On("Update", mock.Anything, m.auth, userID, usersPkg.UpdateParams{
			Password: new("short"),
		}, mock.Anything).Return(nil, authPkg.ErrPasswordTooShort).Once()

		_, err := r.HandlePatchByID(t.Context(), users.PatchByIDInput{
			ID:       userID,
			Password: new("short"),
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		assert.NotEmpty(t, restErr.Fields["password"])
	})

	t.Run("database error", func(t *testing.T) {
		r, m := getInstance(t)

		userID := types.NewIDV7Random()

		m.users.On("Update", mock.Anything, m.auth, userID, usersPkg.UpdateParams{}, mock.Anything).
			Return(nil, db.ErrDB).Once()

		_, err := r.HandlePatchByID(t.Context(), users.PatchByIDInput{
			ID: userID,
		})
		require.ErrorIs(t, err, db.ErrDB)
	})
}
