package users_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/users"
	authMock "busypeople.tech/server/testhelpers/mocks/internals/users"
)

var userColumns = []string{
	"id", "email", "password", "instance_admin",
	"created_at", "updated_at", "active", "locale", "time_zone", "kind",
}

func Test_UserInstance_SetPassword(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, m := getInstance(t)

		ph := authMock.NewAuthHandler(t)
		ph.On("ValidatePassword", mock.Anything, "newPassword1!").Return(nil).Once()
		ph.On("CryptPassword", "newPassword1!").Return("hashed", nil).Once()

		dbUser := testDBUser()
		m.read.ExpectQuery("-- name: SelectUserByID").
			WithArgs(testUserID).
			WillReturnRows(pgxmock.NewRows(userColumns).AddRow(
				dbUser.ID, dbUser.Email, dbUser.Password, dbUser.InstanceAdmin,
				dbUser.CreatedAt, dbUser.UpdatedAt, dbUser.Active, nil, nil, repository.UserKindPerson,
			)).Times(1)

		expectCacheOnceUser(t, m, testUserID)

		m.write.ExpectQuery("-- name: UpdateUser").
			WithArgs(testUserID, db.FromString("hashed"), pgtype.Bool{}, pgtype.Bool{}, repository.NullLocale{}, false, pgtype.Text{}).
			WillReturnRows(pgxmock.NewRows(userColumns).AddRow(
				dbUser.ID, dbUser.Email, "hashed", dbUser.InstanceAdmin,
				dbUser.CreatedAt, dbUser.UpdatedAt, dbUser.Active, nil, nil, repository.UserKindPerson,
			)).Times(1)

		m.cache.On("Delete", t.Context(), userCacheKey(testUserID)).Return().Once()
		m.cache.On("Delete", t.Context(), userEmailCacheKey(dbUser.Email)).Return().Once()

		usr, err := i.Get(t.Context(), testUserID)
		require.NoError(t, err)

		err = usr.SetPassword(t.Context(), ph, "newPassword1!")
		require.NoError(t, err)
		assert.Equal(t, "hashed", usr.Password(), "the instance has the new hash")
	})

	t.Run("bot", func(t *testing.T) {
		ph := authMock.NewAuthHandler(t)
		usr := users.UserFromDB(&repository.User{
			ID:   testUserID,
			Kind: repository.UserKindBot,
		}, nil, nil, nil, nil)

		err := usr.SetPassword(t.Context(), ph, "newPassword1!")
		require.ErrorIs(t, err, users.ErrBot)
	})

	t.Run("validation error", func(t *testing.T) {
		i, m := getInstance(t)

		ph := authMock.NewAuthHandler(t)
		ph.On("ValidatePassword", mock.Anything, "weak").
			Return(errors.New("too weak")).Once()

		dbUser := testDBUser()
		m.read.ExpectQuery("-- name: SelectUserByID").
			WithArgs(testUserID).
			WillReturnRows(pgxmock.NewRows(userColumns).AddRow(
				dbUser.ID, dbUser.Email, dbUser.Password, dbUser.InstanceAdmin,
				dbUser.CreatedAt, dbUser.UpdatedAt, dbUser.Active, nil, nil, repository.UserKindPerson,
			)).Times(1)

		expectCacheOnceUser(t, m, testUserID)

		usr, err := i.Get(t.Context(), testUserID)
		require.NoError(t, err)

		err = usr.SetPassword(t.Context(), ph, "weak")
		require.Error(t, err)
		require.ErrorContains(t, err, "too weak")
	})

	t.Run("crypt error", func(t *testing.T) {
		i, m := getInstance(t)

		ph := authMock.NewAuthHandler(t)
		ph.On("ValidatePassword", mock.Anything, "password").Return(nil).Once()
		ph.On("CryptPassword", "password").Return("", errors.New("crypt failed")).Once()

		dbUser := testDBUser()
		m.read.ExpectQuery("-- name: SelectUserByID").
			WithArgs(testUserID).
			WillReturnRows(pgxmock.NewRows(userColumns).AddRow(
				dbUser.ID, dbUser.Email, dbUser.Password, dbUser.InstanceAdmin,
				dbUser.CreatedAt, dbUser.UpdatedAt, dbUser.Active, nil, nil, repository.UserKindPerson,
			)).Times(1)

		expectCacheOnceUser(t, m, testUserID)

		usr, err := i.Get(t.Context(), testUserID)
		require.NoError(t, err)

		err = usr.SetPassword(t.Context(), ph, "password")
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to hash password")
	})

	t.Run("database error", func(t *testing.T) {
		i, m := getInstance(t)

		ph := authMock.NewAuthHandler(t)
		ph.On("ValidatePassword", mock.Anything, "newPassword1!").Return(nil).Once()
		ph.On("CryptPassword", "newPassword1!").Return("hashed", nil).Once()

		dbUser := testDBUser()
		m.read.ExpectQuery("-- name: SelectUserByID").
			WithArgs(testUserID).
			WillReturnRows(pgxmock.NewRows(userColumns).AddRow(
				dbUser.ID, dbUser.Email, dbUser.Password, dbUser.InstanceAdmin,
				dbUser.CreatedAt, dbUser.UpdatedAt, dbUser.Active, nil, nil, repository.UserKindPerson,
			)).Times(1)

		expectCacheOnceUser(t, m, testUserID)

		m.write.ExpectQuery("-- name: UpdateUser").
			WithArgs(testUserID, db.FromString("hashed"), pgtype.Bool{}, pgtype.Bool{}, repository.NullLocale{}, false, pgtype.Text{}).
			WillReturnError(assert.AnError)

		usr, err := i.Get(t.Context(), testUserID)
		require.NoError(t, err)

		err = usr.SetPassword(t.Context(), ph, "newPassword1!")
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to update user password")
	})
}
