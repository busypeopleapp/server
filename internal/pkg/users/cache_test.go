package users_test

import (
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/pashagolub/pgxmock/v6"
	redis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	authMocks "busypeople.tech/server/testhelpers/mocks/internals/auth"
	usersMock "busypeople.tech/server/testhelpers/mocks/internals/users"
)

// A sign-in reads the account through the cache: once the password changed,
// it must check the new one at once, not the cached hash for 10 minutes.
func TestUserInstance_SetPassword_Cache(t *testing.T) {
	t.Run("a sign-in checks the new password at once", func(t *testing.T) {
		c := cacheInstance(t)
		usr := c.signIn(t, c.oldPassword, c.oldHash)
		require.NotNil(t, usr)

		c.expectUpdate()
		require.NoError(t, usr.SetPassword(t.Context(), c.ph, c.newPassword))

		assert.NotNil(t, c.signIn(t, c.newPassword, c.newHash), "the new password is refused")
		assert.Nil(t, c.signIn(t, c.oldPassword, ""), "the old password is accepted")
	})

	t.Run("in a transaction, a sign-in before the commit does not keep the old password", func(t *testing.T) {
		c := cacheInstance(t)
		usr := c.signIn(t, c.oldPassword, c.oldHash)
		require.NotNil(t, usr)

		c.write.ExpectBegin()
		tx, err := c.write.Begin(t.Context())
		require.NoError(t, err)
		c.expectUpdate()
		require.NoError(t, usr.SetPassword(t.Context(), c.ph, c.newPassword, tx))
		// Not committed yet: a sign-in still reads the old password, and
		// caches it.
		require.NotNil(t, c.signIn(t, c.oldPassword, c.oldHash))
		c.write.ExpectCommit()
		require.NoError(t, tx.Commit(t.Context()))
		usr.ForgetCache(t.Context())

		assert.NotNil(t, c.signIn(t, c.newPassword, c.newHash), "the new password is refused")
		assert.Nil(t, c.signIn(t, c.oldPassword, ""), "the old password is accepted")
	})
}

// cacheCase is the users and the password sign-in of an instance, sharing a
// real cache store on an in-memory Redis, and an account whose password
// changes.
type cacheCase struct {
	auth        *auth.I
	id          types.IDV7
	newHash     string
	newPassword string
	oldHash     string
	oldPassword string
	ph          *usersMock.AuthHandler
	read        pgxmock.PgxConnIface
	write       pgxmock.PgxConnIface
}

const cacheCaseEmail = "alice@example.com"

func cacheInstance(t *testing.T) *cacheCase {
	t.Helper()

	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	store := cachestore.NewStore(client, "", zap.NewNop())
	store.SetOnline(true)

	dbDriver, read, write := testhelpers.GetTestDB(t)
	u := users.New(usersMock.NewAdminLogs(t), usersMock.NewBroker(t), store, dbDriver, zap.NewNop())

	c := &cacheCase{
		auth: auth.New(
			authMocks.NewSettings(t),
			u,
			authMocks.NewBroker(t),
			authMocks.NewGeoIP(t),
			store,
			dbDriver,
			zap.NewNop(),
		),
		id:          types.NewIDV7Random(),
		newPassword: "New-password-2",
		oldPassword: "Old-password-1",
		ph:          usersMock.NewAuthHandler(t),
		read:        read,
		write:       write,
	}
	var err error
	c.oldHash, err = auth.CryptPassword(c.oldPassword)
	require.NoError(t, err)
	c.newHash, err = auth.CryptPassword(c.newPassword)
	require.NoError(t, err)
	return c
}

// signIn signs in with a password; read is the hash the database holds
// when the sign-in reads it, empty when it must come from the cache.
func (c *cacheCase) signIn(t *testing.T, password, read string) users.User {
	t.Helper()
	if read != "" {
		c.read.ExpectQuery("-- name: SelectUserByEmail").WithArgs(cacheCaseEmail).
			WillReturnRows(c.row(read)).Times(1)
	}
	usr, err := c.auth.Classic(t.Context(), cacheCaseEmail, password)
	require.NoError(t, err)
	require.NoError(t, c.read.ExpectationsWereMet(), "the sign-in read the database")
	return usr
}

// expectUpdate expects the new password to be written.
func (c *cacheCase) expectUpdate() {
	c.ph.On("ValidatePassword", mock.Anything, c.newPassword).Return(nil).Once()
	c.ph.On("CryptPassword", c.newPassword).Return(c.newHash, nil).Once()
	c.write.ExpectQuery("-- name: UpdateUser").WithArgs(c.id, pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
		pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).WillReturnRows(c.row(c.newHash)).Times(1)
}

// row is the account as the database answers it, with a password hash.
func (c *cacheCase) row(hash string) *pgxmock.Rows {
	now := time.Now()
	return pgxmock.NewRows(userColumns).AddRow(c.id, cacheCaseEmail, hash, false, now, now, true, nil, nil,
		repository.UserKindPerson)
}
