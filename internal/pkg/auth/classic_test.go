package auth_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/testhelpers"
)

func Test_I_Classic(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, m := getInstance(t)

		user := testhelpers.GetTestUser(t)
		m.users.EXPECT().GetByEmail(mock.Anything, user.Email()).Return(user, nil).Once()

		logged := testhelpers.WatchMetric(t, "bp_auth_logins_total", "result", "success")
		res, err := i.Classic(t.Context(), user.Email(), "password123")
		require.NoError(t, err)
		assert.Equal(t, user, res)
		logged(1)
	})

	t.Run("user not found", func(t *testing.T) {
		i, m := getInstance(t)

		m.users.EXPECT().GetByEmail(mock.Anything, "foo@bar.com").Return(nil, users.ErrNoSuchUser).Once()

		refused := testhelpers.WatchMetric(t, "bp_auth_logins_total", "result", "bad_credentials")
		res, err := i.Classic(t.Context(), "foo@bar.com", "password123")
		assert.Nil(t, res)
		require.NoError(t, err)
		refused(1)
	})

	t.Run("database error", func(t *testing.T) {
		i, m := getInstance(t)

		m.users.EXPECT().GetByEmail(mock.Anything, "foo@bar.com").Return(nil, assert.AnError).Once()

		failed := testhelpers.WatchMetric(t, "bp_auth_logins_total", "result", "error")
		res, err := i.Classic(t.Context(), "foo@bar.com", "password123")
		assert.Nil(t, res)
		require.ErrorIs(t, err, assert.AnError)
		failed(1)
	})

	t.Run("no password yet", func(t *testing.T) {
		i, m := getInstance(t)

		user := users.UserFromDB(&repository.User{
			Active:        true,
			CreatedAt:     time.Date(1982, 4, 9, 15, 10, 10, 50, time.UTC),
			Email:         "foo@bar.com",
			ID:            testhelpers.GetTestUser(t).ID(),
			InstanceAdmin: false,
			Password:      db.NullString(""), // No password
		}, nil, nil, nil, nil)
		m.users.EXPECT().GetByEmail(mock.Anything, "foo@bar.com").Return(user, nil).Once()

		refused := testhelpers.WatchMetric(t, "bp_auth_logins_total", "result", "inactive")
		res, err := i.Classic(t.Context(), "foo@bar.com", "password123")
		assert.Nil(t, res)
		require.ErrorIs(t, err, auth.ErrNotValidatedYet)
		refused(1)
	})

	t.Run("invalid hash", func(t *testing.T) {
		i, m := getInstance(t)

		user := users.UserFromDB(&repository.User{
			Active:        true,
			CreatedAt:     time.Date(1982, 4, 9, 15, 10, 10, 50, time.UTC),
			Email:         "foo@bar.com",
			ID:            testhelpers.GetTestUser(t).ID(),
			InstanceAdmin: false,
			Password:      db.NullString("coucou"), // Bad hash
		}, nil, nil, nil, nil)
		m.users.EXPECT().GetByEmail(mock.Anything, "foo@bar.com").Return(user, nil).Once()

		res, err := i.Classic(t.Context(), "foo@bar.com", "password123")
		assert.Nil(t, res)
		require.ErrorContains(t, err, "hash is not in the correct format")
	})

	t.Run("bad password", func(t *testing.T) {
		i, m := getInstance(t)

		user := testhelpers.GetTestUser(t)
		m.users.EXPECT().GetByEmail(mock.Anything, "foo@bar.com").Return(user, nil).Once()

		refused := testhelpers.WatchMetric(t, "bp_auth_logins_total", "result", "bad_credentials")
		res, err := i.Classic(t.Context(), "foo@bar.com", "coucou")
		assert.Nil(t, res)
		require.NoError(t, err)
		refused(1)
	})
}
