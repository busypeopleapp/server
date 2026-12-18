package users_test

import (
	"crypto/sha256"
	"fmt"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

var testUserID, _ = types.NewIDV7("b1ceab08-1e2d-7d47-a563-e68c1d685b28")

func testDBUser() *repository.User {
	return &repository.User{
		ID:            testUserID,
		Email:         "foo@bar.com",
		Active:        true,
		InstanceAdmin: false,
		CreatedAt:     time.Date(1982, 4, 9, 15, 10, 10, 50, time.UTC),
		UpdatedAt:     time.Date(1982, 4, 9, 15, 10, 10, 50, time.UTC),
	}
}

func userCacheKey(id types.IDV7) string {
	return fmt.Sprintf("user:%s", id.String())
}

func userEmailCacheKey(email string) string {
	h := sha256.New()
	h.Write([]byte(email))
	return fmt.Sprintf("user-email:%x", h.Sum(nil))
}

func expectCacheOnceUser(
	t *testing.T,
	m *mocks,
	id types.IDV7,
) {
	t.Helper()

	row := &repository.User{}
	m.cache.On(
		"Once",
		t.Context(),
		userCacheKey(id),
		&row,
		mock.AnythingOfType("time.Duration"),
		mock.Anything,
	).Return(nil).Run(func(args mock.Arguments) {
		fn, ok := args.Get(4).(cachestore.OnceFn)
		require.True(t, ok)
		v, err := fn(t.Context())
		require.NoError(t, err)
		got, ok := v.(*repository.User)
		require.True(t, ok)
		dest := args.Get(2).(**repository.User)
		*dest = got
	}).Once()
}

func expectCacheOnceUserError(
	t *testing.T,
	m *mocks,
	id types.IDV7,
	err error,
) {
	t.Helper()

	row := &repository.User{}
	m.cache.On(
		"Once",
		t.Context(),
		userCacheKey(id),
		&row,
		mock.AnythingOfType("time.Duration"),
		mock.Anything,
	).Return(err).Once()
}

func expectCacheOnceUserByEmail(
	t *testing.T,
	m *mocks,
	email string,
) {
	t.Helper()

	row := &repository.User{}
	m.cache.On(
		"Once",
		t.Context(),
		userEmailCacheKey(email),
		&row,
		mock.AnythingOfType("time.Duration"),
		mock.Anything,
	).Return(nil).Run(func(args mock.Arguments) {
		fn, ok := args.Get(4).(cachestore.OnceFn)
		require.True(t, ok)
		v, err := fn(t.Context())
		require.NoError(t, err)
		got, ok := v.(*repository.User)
		require.True(t, ok)
		dest := args.Get(2).(**repository.User)
		*dest = got
	}).Once()
}

func expectCacheOnceUserByEmailError(
	t *testing.T,
	m *mocks,
	email string,
	err error,
) {
	t.Helper()

	row := &repository.User{}
	m.cache.On(
		"Once",
		t.Context(),
		userEmailCacheKey(email),
		&row,
		mock.AnythingOfType("time.Duration"),
		mock.Anything,
	).Return(err).Once()
}

func setupGetUser(t *testing.T, m *mocks) {
	t.Helper()

	dbUser := testDBUser()
	m.read.ExpectQuery("-- name: SelectUserByID").
		WithArgs(testUserID).
		WillReturnRows(pgxmock.NewRows(userColumns).AddRow(
			dbUser.ID, dbUser.Email, dbUser.Password, dbUser.InstanceAdmin,
			dbUser.CreatedAt, dbUser.UpdatedAt, dbUser.Active, nil, nil, repository.UserKindPerson,
		)).Times(1)

	expectCacheOnceUser(t, m, testUserID)
}

func Test_Instance_Get(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, m := getInstance(t)

		dbUser := testDBUser()
		m.read.ExpectQuery("-- name: SelectUserByID").
			WithArgs(testUserID).
			WillReturnRows(pgxmock.NewRows(userColumns).AddRow(
				dbUser.ID, dbUser.Email, dbUser.Password, dbUser.InstanceAdmin,
				dbUser.CreatedAt, dbUser.UpdatedAt, dbUser.Active, nil, nil, repository.UserKindPerson,
			)).Times(1)

		expectCacheOnceUser(t, m, testUserID)

		got, err := i.Get(t.Context(), testUserID)
		require.NoError(t, err)
		assert.Equal(t, testUserID, got.ID())
		assert.Equal(t, "foo@bar.com", got.Email())
		assert.True(t, got.Active())
		assert.False(t, got.InstanceAdmin())
	})

	t.Run("not found", func(t *testing.T) {
		i, m := getInstance(t)

		id := types.NewIDV7Random()

		expectCacheOnceUserError(t, m, id, db.ErrNoRows)

		got, err := i.Get(t.Context(), id)
		require.ErrorIs(t, err, users.ErrNoSuchUser)
		assert.Nil(t, got)
	})

	t.Run("database error", func(t *testing.T) {
		i, m := getInstance(t)

		id := types.NewIDV7Random()

		expectCacheOnceUserError(t, m, id, assert.AnError)

		got, err := i.Get(t.Context(), id)
		require.ErrorIs(t, err, db.ErrDB)
		assert.Nil(t, got)
	})
}

func Test_Instance_GetByEmail(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, m := getInstance(t)

		dbUser := testDBUser()
		m.read.ExpectQuery("-- name: SelectUserByEmail").
			WithArgs("foo@bar.com").
			WillReturnRows(pgxmock.NewRows(userColumns).AddRow(
				dbUser.ID, dbUser.Email, dbUser.Password, dbUser.InstanceAdmin,
				dbUser.CreatedAt, dbUser.UpdatedAt, dbUser.Active, nil, nil, repository.UserKindPerson,
			)).Times(1)

		expectCacheOnceUserByEmail(t, m, "foo@bar.com")

		got, err := i.GetByEmail(t.Context(), "foo@bar.com")
		require.NoError(t, err)
		assert.Equal(t, testUserID, got.ID())
		assert.Equal(t, "foo@bar.com", got.Email())
	})

	t.Run("not found", func(t *testing.T) {
		i, m := getInstance(t)

		expectCacheOnceUserByEmailError(t, m, "unknown@bar.com", db.ErrNoRows)

		got, err := i.GetByEmail(t.Context(), "unknown@bar.com")
		require.ErrorIs(t, err, users.ErrNoSuchUser)
		assert.Nil(t, got)
	})

	t.Run("database error", func(t *testing.T) {
		i, m := getInstance(t)

		expectCacheOnceUserByEmailError(t, m, "foo@bar.com", assert.AnError)

		got, err := i.GetByEmail(t.Context(), "foo@bar.com")
		require.ErrorIs(t, err, db.ErrDB)
		assert.Nil(t, got)
	})
}
