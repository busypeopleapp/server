package users_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/resources/users"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	usersPkg "busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandlePost(t *testing.T) {
	t.Run("happy path without locale", func(t *testing.T) {
		r, m := getInstance(t)

		usr := testhelpers.GetTestUser(t)

		m.users.On("Create", mock.Anything, usersPkg.CreateParams{
			Email: "test@example.com",
		}, mock.Anything).Return(usr, nil).Once()

		resp, err := r.HandlePost(t.Context(), users.PostInput{
			Email: "test@example.com",
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)

		out, ok := resp.Response.(users.UserOutput)
		require.True(t, ok)
		assert.Equal(t, usr.ID(), out.ID)
		assert.Equal(t, usr.Email(), out.Email)
	})

	t.Run("happy path with locale", func(t *testing.T) {
		r, m := getInstance(t)

		usr := testhelpers.GetTestUser(t)

		m.users.On("Create", mock.Anything, usersPkg.CreateParams{
			Email:  "test@example.com",
			Locale: repository.LocaleFrFR,
		}, mock.Anything).Return(usr, nil).Once()

		resp, err := r.HandlePost(t.Context(), users.PostInput{
			Email:  "test@example.com",
			Locale: repository.LocaleFrFR,
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)

		out, ok := resp.Response.(users.UserOutput)
		require.True(t, ok)
		assert.Equal(t, usr.Email(), out.Email)
	})

	t.Run("email conflict", func(t *testing.T) {
		r, m := getInstance(t)

		m.users.On("Create", mock.Anything, usersPkg.CreateParams{
			Email: "taken@example.com",
		}, mock.Anything).Return(nil, usersPkg.ErrEmailAlreadyExists).Once()

		_, err := r.HandlePost(t.Context(), users.PostInput{
			Email: "taken@example.com",
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Conflict, restErr.Type)
	})

	t.Run("database error", func(t *testing.T) {
		r, m := getInstance(t)

		m.users.On("Create", mock.Anything, usersPkg.CreateParams{
			Email: "test@example.com",
		}, mock.Anything).Return(nil, db.ErrDB).Once()

		_, err := r.HandlePost(t.Context(), users.PostInput{
			Email: "test@example.com",
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to create user")
	})
}
