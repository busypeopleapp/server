package testhelpers

import (
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
	cachestoreMocks "busypeople.tech/server/testhelpers/mocks/internals/cachestore"
)

// GetTestUser returns a test user for use in tests.
// Its password is set to "password123".
func GetTestUser(t testing.TB, withUserID ...types.IDV7) users.User {
	t.Helper()
	var userID types.IDV7

	if len(withUserID) > 0 {
		userID = withUserID[0]
	} else {
		var err error
		userID, err = types.NewIDV7("b1ceab08-1e2d-7d47-a563-e68c1d685b28")
		require.NoError(t, err)
	}

	return users.UserFromDB(&repository.User{
		Active:        true,
		CreatedAt:     time.Date(1982, 4, 9, 15, 10, 10, 50, time.UTC),
		Email:         "foo@bar.com",
		ID:            userID,
		InstanceAdmin: false,
		Password: db.NullString(
			"$argon2id$v=19$m=65536,t=1,p=2$lws66rwFxRxD+haSqm6vhQ$gAVgblXO+QZDENy20ZC6z9p66WhIpg8EInScJGgtdCw",
		),
		Locale: repository.NullLocale{Valid: true, Locale: "fr_FR"},
	}, nil, emptyNamesCache(t), nil, nil)
}

// GetTestAdminUser returns a test user which is instance administrator for use in tests.
// Its password is set to "password123".
func GetTestAdminUser(t testing.TB, withUserID ...types.IDV7) users.User {
	t.Helper()
	var userID types.IDV7

	if len(withUserID) > 0 {
		userID = withUserID[0]
	} else {
		var err error
		userID, err = types.NewIDV7("b1ceab08-1e2d-7d47-a563-e68c1d685b28")
		require.NoError(t, err)
	}

	return users.UserFromDB(&repository.User{
		Active:        true,
		CreatedAt:     time.Date(1982, 4, 9, 15, 10, 10, 50, time.UTC),
		Email:         "foo@bar.com",
		ID:            userID,
		InstanceAdmin: true,
		Password: db.NullString(
			"$argon2id$v=19$m=65536,t=1,p=2$lws66rwFxRxD+haSqm6vhQ$gAVgblXO+QZDENy20ZC6z9p66WhIpg8EInScJGgtdCw",
		),
		Locale: repository.NullLocale{Valid: true, Locale: "fr_FR"},
	}, nil, emptyNamesCache(t), nil, nil)
}

// ExpectDBGetUserByID sets up the expectation for the GetUserByID query in database.
// If notFound is true, ErrNoRows is returned.
func ExpectDBGetUserByID(
	t testing.TB,
	mockDB pgxmock.PgxConnIface,
	id types.IDV7,
	user users.User,
	notFound ...bool,
) {
	t.Helper()

	expect := mockDB.ExpectQuery("-- name: GetUserByID").WithArgs(id)

	if len(notFound) > 0 && notFound[0] {
		expect.WillReturnError(db.ErrNoRows)
		return
	}

	expect.WillReturnRows(mockDB.NewRows([]string{
		"id",
		"email",
		"password",
		"instance_admin",
		"created_at",
		"updated_at",
		"active",
		"locale",
		"time_zone",
		"kind",
	}).
		AddRow(
			user.ID(),
			user.Email(),
			user.Password(),
			user.InstanceAdmin(),
			user.CreatedAt(),
			user.UpdatedAt(),
			user.Active(),
			nil, nil, repository.UserKindPerson,
		)).Times(1)
}

// ExpectDBGetUserByEmail sets up the expectation for the GetUserByEmail query in database.
// If notFound is true, ErrNoRows is returned.
func ExpectDBGetUserByEmail(
	t testing.TB,
	mockDB pgxmock.PgxConnIface,
	email string,
	user users.User,
	notFound ...bool,
) {
	t.Helper()

	expect := mockDB.ExpectQuery("-- name: GetUserByEmail").WithArgs(email)

	if len(notFound) > 0 && notFound[0] {
		expect.WillReturnError(db.ErrNoRows)
		return
	}

	expect.WillReturnRows(mockDB.NewRows([]string{
		"id",
		"email",
		"password",
		"instance_admin",
		"created_at",
		"updated_at",
		"active",
		"locale",
		"time_zone",
		"kind",
	}).
		AddRow(
			user.ID(),
			user.Email(),
			user.Password(),
			user.InstanceAdmin(),
			user.CreatedAt(),
			user.UpdatedAt(),
			user.Active(),
			nil, nil, repository.UserKindPerson,
		)).Times(1)
}

// emptyNamesCache returns a cachestore.Storer mock whose Once always returns
// an error, so that GetNames falls back to its default without exercising the
// database, and whose Delete does nothing.
func emptyNamesCache(t testing.TB) *cachestoreMocks.Storer {
	t.Helper()
	store := cachestoreMocks.NewStorer(t)
	store.On("Once", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(db.ErrNoRows).Maybe()
	// ForgetCache, after an update of the user.
	store.On("Delete", mock.Anything, mock.Anything).Return().Maybe()
	return store
}
