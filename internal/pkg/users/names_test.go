package users_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

var namesColumns = []string{
	"user", "workspace", "title", "first_name", "middle_name", "last_name", "nickname",
}

func namesCacheKey(workspace types.NullIDV7) string {
	if workspace.Valid {
		return fmt.Sprintf("user:user_names:%s:%s", testUserID.String(), workspace.String())
	}
	return fmt.Sprintf("user:user_names:%s:instance", testUserID.String())
}

func expectCacheOnceNames(
	t *testing.T,
	m *mocks,
	workspace types.NullIDV7,
) {
	t.Helper()

	names := users.Names{}
	m.cache.On(
		"Once",
		t.Context(),
		namesCacheKey(workspace),
		&names,
		mock.AnythingOfType("time.Duration"),
		mock.Anything,
	).Return(nil).Run(func(args mock.Arguments) {
		fn, ok := args.Get(4).(cachestore.OnceFn)
		require.True(t, ok)
		v, err := fn(t.Context())
		require.NoError(t, err)
		got, ok := v.(users.Names)
		require.True(t, ok)
		dest := args.Get(2).(*users.Names)
		*dest = got
	}).Once()
}

func expectCacheOnceNamesError(
	t *testing.T,
	m *mocks,
	workspace types.NullIDV7,
) {
	t.Helper()

	names := users.Names{}
	m.cache.On(
		"Once",
		t.Context(),
		namesCacheKey(workspace),
		&names,
		mock.AnythingOfType("time.Duration"),
		mock.Anything,
	).Return(nil).Run(func(args mock.Arguments) {
		fn, ok := args.Get(4).(cachestore.OnceFn)
		require.True(t, ok)
		_, err := fn(t.Context())
		require.Error(t, err)
	}).Once()
}

func Test_UserInstance_GetNames(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, m := getInstance(t)

		setupGetUser(t, m)

		m.read.ExpectQuery("-- name: SelectUsersNames").
			WithArgs(testUserID, types.NullIDV7{}).
			WillReturnRows(pgxmock.NewRows(namesColumns).
				AddRow(testUserID, types.NullIDV7{}, db.FromString("Dr"), db.FromString("Jane"), db.FromString("M"), db.FromString("Doe"), db.FromString("JD")),
			).Times(1)

		expectCacheOnceNames(t, m, types.NullIDV7{})

		usr, err := i.Get(t.Context(), testUserID)
		require.NoError(t, err)

		got, err := usr.GetNames(t.Context(), types.NullIDV7{})
		require.NoError(t, err)
		assert.Equal(t, new("Dr"), got.Title)
		assert.Equal(t, new("Jane"), got.FirstName)
		assert.Equal(t, new("M"), got.MiddleName)
		assert.Equal(t, new("Doe"), got.LastName)
		assert.Equal(t, new("JD"), got.NickName)
	})

	t.Run("happy path with workspace", func(t *testing.T) {
		i, m := getInstance(t)
		wsID := types.NewNullIDV7Random()

		setupGetUser(t, m)

		m.read.ExpectQuery("-- name: SelectUsersNames").
			WithArgs(testUserID, wsID).
			WillReturnRows(pgxmock.NewRows(namesColumns).
				AddRow(testUserID, wsID, pgtype.Text{}, db.FromString("Alice"), pgtype.Text{}, pgtype.Text{}, pgtype.Text{}),
			).Times(1)

		expectCacheOnceNames(t, m, wsID)

		usr, err := i.Get(t.Context(), testUserID)
		require.NoError(t, err)

		got, err := usr.GetNames(t.Context(), wsID)
		require.NoError(t, err)
		assert.Nil(t, got.Title)
		assert.Equal(t, new("Alice"), got.FirstName)
		assert.Nil(t, got.MiddleName)
		assert.Nil(t, got.LastName)
		assert.Nil(t, got.NickName)
	})

	t.Run("database error", func(t *testing.T) {
		i, m := getInstance(t)

		setupGetUser(t, m)

		m.read.ExpectQuery("-- name: SelectUsersNames").
			WithArgs(testUserID, types.NullIDV7{}).
			WillReturnError(assert.AnError)

		expectCacheOnceNamesError(t, m, types.NullIDV7{})

		usr, err := i.Get(t.Context(), testUserID)
		require.NoError(t, err)

		_, err = usr.GetNames(t.Context(), types.NullIDV7{})
		require.NoError(t, err) // Once swallows the error from fn and returns nil
	})
}

func Test_UserInstance_SetNames(t *testing.T) {
	t.Run("no changes returns current names via cache", func(t *testing.T) {
		i, m := getInstance(t)

		setupGetUser(t, m)

		m.read.ExpectQuery("-- name: SelectUsersNames").
			WithArgs(testUserID, types.NullIDV7{}).
			WillReturnRows(pgxmock.NewRows(namesColumns).
				AddRow(testUserID, types.NullIDV7{}, db.FromString("Mr"), db.FromString("John"), pgtype.Text{}, db.FromString("Doe"), pgtype.Text{}),
			).Times(1)

		expectCacheOnceNames(t, m, types.NullIDV7{})

		usr, err := i.Get(t.Context(), testUserID)
		require.NoError(t, err)

		got, err := usr.SetNames(t.Context(), types.NullIDV7{}, users.Names{})
		require.NoError(t, err)
		assert.Equal(t, new("Mr"), got.Title)
		assert.Equal(t, new("John"), got.FirstName)
		assert.Nil(t, got.MiddleName)
		assert.Equal(t, new("Doe"), got.LastName)
		assert.Nil(t, got.NickName)
	})

	t.Run("no changes cache error", func(t *testing.T) {
		i, m := getInstance(t)

		setupGetUser(t, m)

		names := users.Names{}
		m.cache.On(
			"Once",
			t.Context(),
			namesCacheKey(types.NullIDV7{}),
			&names,
			mock.AnythingOfType("time.Duration"),
			mock.Anything,
		).Return(assert.AnError).Once()

		usr, err := i.Get(t.Context(), testUserID)
		require.NoError(t, err)

		_, err = usr.SetNames(t.Context(), types.NullIDV7{}, users.Names{})
		require.Error(t, err)
		require.ErrorIs(t, err, assert.AnError)
	})

	t.Run("set first and last name", func(t *testing.T) {
		i, m := getInstance(t)

		setupGetUser(t, m)

		m.write.ExpectQuery("-- name: UpsertUserNames").
			WithArgs(
				testUserID,
				types.NullIDV7{},
				pgtype.Text{},          // title
				db.FromString("Jane"),  // first_name
				pgtype.Text{},          // middle_name
				db.FromString("Smith"), // last_name
				pgtype.Text{},          // nickname
				pgtype.Bool{},          // remove_title
				pgtype.Bool{},          // remove_first_name
				pgtype.Bool{},          // remove_middle_name
				pgtype.Bool{},          // remove_last_name
				pgtype.Bool{},          // remove_nickname
			).
			WillReturnRows(pgxmock.NewRows(namesColumns).
				AddRow(testUserID, types.NullIDV7{}, pgtype.Text{}, db.FromString("Jane"), pgtype.Text{}, db.FromString("Smith"), pgtype.Text{}),
			).Times(1)

		m.cache.On("Delete", t.Context(), namesCacheKey(types.NullIDV7{})).Return().Once()

		usr, err := i.Get(t.Context(), testUserID)
		require.NoError(t, err)

		got, err := usr.SetNames(t.Context(), types.NullIDV7{}, users.Names{
			FirstName: new("Jane"),
			LastName:  new("Smith"),
		})
		require.NoError(t, err)
		assert.Nil(t, got.Title)
		assert.Equal(t, new("Jane"), got.FirstName)
		assert.Nil(t, got.MiddleName)
		assert.Equal(t, new("Smith"), got.LastName)
		assert.Nil(t, got.NickName)
	})

	t.Run("remove a name field with empty string", func(t *testing.T) {
		i, m := getInstance(t)

		setupGetUser(t, m)

		m.write.ExpectQuery("-- name: UpsertUserNames").
			WithArgs(
				testUserID,
				types.NullIDV7{},
				pgtype.Text{},     // title
				pgtype.Text{},     // first_name
				pgtype.Text{},     // middle_name
				pgtype.Text{},     // last_name
				pgtype.Text{},     // nickname
				pgtype.Bool{},     // remove_title
				db.FromBool(true), // remove_first_name
				pgtype.Bool{},     // remove_middle_name
				pgtype.Bool{},     // remove_last_name
				pgtype.Bool{},     // remove_nickname
			).
			WillReturnRows(pgxmock.NewRows(namesColumns).
				AddRow(testUserID, types.NullIDV7{}, pgtype.Text{}, pgtype.Text{}, pgtype.Text{}, pgtype.Text{}, pgtype.Text{}),
			).Times(1)

		m.cache.On("Delete", t.Context(), namesCacheKey(types.NullIDV7{})).Return().Once()

		usr, err := i.Get(t.Context(), testUserID)
		require.NoError(t, err)

		got, err := usr.SetNames(t.Context(), types.NullIDV7{}, users.Names{
			FirstName: new(""),
		})
		require.NoError(t, err)
		assert.Nil(t, got.FirstName)
	})

	t.Run("set all fields", func(t *testing.T) {
		i, m := getInstance(t)
		wsID := types.NewNullIDV7Random()

		setupGetUser(t, m)

		m.write.ExpectQuery("-- name: UpsertUserNames").
			WithArgs(
				testUserID,
				wsID,
				db.FromString("Dr"),     // title
				db.FromString("Alice"),  // first_name
				db.FromString("M"),      // middle_name
				db.FromString("Wonder"), // last_name
				db.FromString("Ali"),    // nickname
				pgtype.Bool{},           // remove_title
				pgtype.Bool{},           // remove_first_name
				pgtype.Bool{},           // remove_middle_name
				pgtype.Bool{},           // remove_last_name
				pgtype.Bool{},           // remove_nickname
			).
			WillReturnRows(pgxmock.NewRows(namesColumns).
				AddRow(testUserID, wsID, db.FromString("Dr"), db.FromString("Alice"), db.FromString("M"), db.FromString("Wonder"), db.FromString("Ali")),
			).Times(1)

		m.cache.On("Delete", t.Context(), namesCacheKey(wsID)).Return().Once()

		usr, err := i.Get(t.Context(), testUserID)
		require.NoError(t, err)

		got, err := usr.SetNames(t.Context(), wsID, users.Names{
			Title:      new("Dr"),
			FirstName:  new("Alice"),
			MiddleName: new("M"),
			LastName:   new("Wonder"),
			NickName:   new("Ali"),
		})
		require.NoError(t, err)
		assert.Equal(t, new("Dr"), got.Title)
		assert.Equal(t, new("Alice"), got.FirstName)
		assert.Equal(t, new("M"), got.MiddleName)
		assert.Equal(t, new("Wonder"), got.LastName)
		assert.Equal(t, new("Ali"), got.NickName)
	})

	t.Run("mix set and remove", func(t *testing.T) {
		i, m := getInstance(t)

		setupGetUser(t, m)

		m.write.ExpectQuery("-- name: UpsertUserNames").
			WithArgs(
				testUserID,
				types.NullIDV7{},
				db.FromString("Mrs"), // title (set)
				pgtype.Text{},        // first_name
				pgtype.Text{},        // middle_name
				pgtype.Text{},        // last_name
				pgtype.Text{},        // nickname
				pgtype.Bool{},        // remove_title
				pgtype.Bool{},        // remove_first_name
				pgtype.Bool{},        // remove_middle_name
				db.FromBool(true),    // remove_last_name (remove)
				pgtype.Bool{},        // remove_nickname
			).
			WillReturnRows(pgxmock.NewRows(namesColumns).
				AddRow(testUserID, types.NullIDV7{}, db.FromString("Mrs"), pgtype.Text{}, pgtype.Text{}, pgtype.Text{}, pgtype.Text{}),
			).Times(1)

		m.cache.On("Delete", t.Context(), namesCacheKey(types.NullIDV7{})).Return().Once()

		usr, err := i.Get(t.Context(), testUserID)
		require.NoError(t, err)

		got, err := usr.SetNames(t.Context(), types.NullIDV7{}, users.Names{
			Title:    new("Mrs"),
			LastName: new(""),
		})
		require.NoError(t, err)
		assert.Equal(t, new("Mrs"), got.Title)
		assert.Nil(t, got.LastName)
	})

	t.Run("validation error title too long", func(t *testing.T) {
		i, m := getInstance(t)

		setupGetUser(t, m)

		usr, err := i.Get(t.Context(), testUserID)
		require.NoError(t, err)

		_, err = usr.SetNames(t.Context(), types.NullIDV7{}, users.Names{
			Title: new(strings.Repeat("x", 9)),
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "invalid names")
	})

	t.Run("upsert database error", func(t *testing.T) {
		i, m := getInstance(t)

		setupGetUser(t, m)

		m.write.ExpectQuery("-- name: UpsertUserNames").
			WithArgs(
				testUserID,
				types.NullIDV7{},
				db.FromString("Mr"),
				pgtype.Text{},
				pgtype.Text{},
				pgtype.Text{},
				pgtype.Text{},
				pgtype.Bool{},
				pgtype.Bool{},
				pgtype.Bool{},
				pgtype.Bool{},
				pgtype.Bool{},
			).
			WillReturnError(assert.AnError)

		usr, err := i.Get(t.Context(), testUserID)
		require.NoError(t, err)

		_, err = usr.SetNames(t.Context(), types.NullIDV7{}, users.Names{
			Title: new("Mr"),
		})
		require.Error(t, err)
		require.ErrorIs(t, err, assert.AnError)
	})
}
