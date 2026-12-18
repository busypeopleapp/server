package signin_test

import (
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/signin"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	usersMocks "busypeople.tech/server/testhelpers/mocks/internals/users"
)

func TestInstance_Identities(t *testing.T) {
	t.Run("an account without password cannot remove its only identity", func(t *testing.T) {
		i, m := getInstance(t)
		usr := passwordless(t)
		m.read.ExpectQuery("-- name: SelectAuthIdentitiesByUser").WithArgs(usr.ID()).
			WillReturnRows(pgxmock.NewRows(identityColumns).AddRow(types.NewIDV7Random(), usr.ID(), signin.ProviderGoogle,
				"g-1", types.NullIDV7{}, "foo@bar.com", time.Now(), db.FromTimePTR(nil), db.NullString("")))

		list, err := i.Identities(t.Context(), usr)
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.False(t, list[0].Removable)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: CountAuthIdentitiesByUser").WithArgs(usr.ID()).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(1)))
		m.write.ExpectRollback()
		require.ErrorIs(t, i.Unlink(t.Context(), usr, list[0].ID), signin.ErrLastMethod)
	})

	t.Run("an account with a password unlinks any identity", func(t *testing.T) {
		i, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)
		id := types.NewIDV7Random()

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: CountAuthIdentitiesByUser").WithArgs(usr.ID()).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(1)))
		m.write.ExpectQuery("-- name: DeleteAuthIdentity").WithArgs(id, usr.ID()).
			WillReturnRows(pgxmock.NewRows([]string{"provider"}).AddRow(signin.ProviderGoogle))
		m.write.ExpectCommit()
		sent := expectMail(m, usr.ID(), "sign_in_method_unlinked")
		require.NoError(t, i.Unlink(t.Context(), usr, id))
		assert.Equal(t, "You can no longer sign in with Google.", sent().Data.Lead)
	})

	t.Run("an identity of someone else is not found", func(t *testing.T) {
		i, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)
		id := types.NewIDV7Random()

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: CountAuthIdentitiesByUser").WithArgs(usr.ID()).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(2)))
		m.write.ExpectQuery("-- name: DeleteAuthIdentity").WithArgs(id, usr.ID()).
			WillReturnRows(pgxmock.NewRows([]string{"provider"}))
		m.write.ExpectRollback()
		require.ErrorIs(t, i.Unlink(t.Context(), usr, id), signin.ErrNoSuchIdentity)
	})
}

func TestInstance_Statuses(t *testing.T) {
	i, m := getInstance(t)
	offer(m, signin.ProviderGoogle)
	for _, p := range signin.Providers[1:] {
		m.settings.On("GetBool", mock.Anything, signin.SettingsCategory, signin.SettingMethod(p)).
			Return(false, nil).
			Maybe()
	}

	list, err := i.Statuses(t.Context())
	require.NoError(t, err)
	require.Len(t, list, len(signin.Providers))
	assert.Equal(t, signin.ProviderStatus{
		Provider: signin.ProviderGoogle, Enabled: true, Configured: true,
		CallbackURL: apiURL + "/auth/google/callback",
	}, list[0])
	assert.False(t, list[1].Enabled)
}

// passwordless is an account without password.
func passwordless(t *testing.T) *usersMocks.User {
	t.Helper()
	usr := usersMocks.NewUser(t)
	usr.On("ID").Return(types.NewIDV7Random()).Maybe()
	usr.On("HasPassword").Return(false).Maybe()
	return usr
}
