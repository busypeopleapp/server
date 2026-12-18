package users_test

import (
	"math"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

var selectUsersColumns = []string{
	"id", "email", "password", "instance_admin",
	"created_at", "updated_at", "active", "locale", "time_zone", "kind",
	"full_count",
}

// personKind is the kind filter List sends unless Bots is set.
var personKind = repository.NullUserKind{Valid: true, UserKind: repository.UserKindPerson}

// defaultSelectUsersArgs returns the default args for SelectUsers: limit, offset, workspace, email, kind, order, desc.
func defaultSelectUsersArgs(limit, offset int32) []any {
	return []any{limit, offset, types.NullIDV7{}, pgtype.Text{}, personKind, pgtype.Text{}, pgtype.Bool{}}
}

func Test_Instance_List(t *testing.T) {
	i, m := getInstance(t)

	now := time.Now()
	id1 := types.NewIDV7Random()

	t.Run("happy path no results", func(t *testing.T) {
		m.read.ExpectQuery("-- name: SelectUsers").
			WithArgs(defaultSelectUsersArgs(20, 0)...).
			WillReturnRows(pgxmock.NewRows(selectUsersColumns)).Times(1)

		res, count, err := i.List(t.Context(), users.ListParams{Limit: 20})
		require.NoError(t, err)
		assert.Empty(t, res)
		assert.Equal(t, int64(0), count)
	})

	t.Run("happy path with results", func(t *testing.T) {
		m.read.ExpectQuery("-- name: SelectUsers").
			WithArgs(defaultSelectUsersArgs(1, 0)...).
			WillReturnRows(pgxmock.NewRows(selectUsersColumns).
				AddRow(id1, "alice@example.com", nil, false, now, now, true, nil, nil, repository.UserKindPerson, int64(math.MaxInt32)),
			).Times(1)

		res, count, err := i.List(t.Context(), users.ListParams{Limit: 1})
		require.NoError(t, err)
		require.Len(t, res, 1)
		assert.Equal(t, id1.String(), res[0].ID().String())
		assert.Equal(t, int64(math.MaxInt32), count)
	})

	t.Run("happy path with email filter", func(t *testing.T) {
		m.read.ExpectQuery("-- name: SelectUsers").
			WithArgs(int32(1), int32(0), types.NullIDV7{}, db.FromString("alice@example.com"), personKind, pgtype.Text{}, pgtype.Bool{}).
			WillReturnRows(pgxmock.NewRows(selectUsersColumns).
				AddRow(id1, "alice@example.com", nil, false, now, now, true, nil, nil, repository.UserKindPerson, int64(1)),
			).Times(1)

		email := "alice@example.com"
		res, count, err := i.List(t.Context(), users.ListParams{Limit: 1, Email: &email})
		require.NoError(t, err)
		require.Len(t, res, 1)
		assert.Equal(t, int64(1), count)
	})

	t.Run("happy path with workspace filter", func(t *testing.T) {
		wsID := types.NewIDV7Random()

		m.read.ExpectQuery("-- name: SelectUsers").
			WithArgs(int32(1), int32(0), types.NewNullIDV7FromIDV7(&wsID), pgtype.Text{}, personKind, pgtype.Text{}, pgtype.Bool{}).
			WillReturnRows(pgxmock.NewRows(selectUsersColumns).
				AddRow(id1, "alice@example.com", nil, false, now, now, true, nil, nil, repository.UserKindPerson, int64(1)),
			).Times(1)

		res, count, err := i.List(t.Context(), users.ListParams{
			Limit:     1,
			Workspace: types.NewNullIDV7FromIDV7(&wsID),
		})
		require.NoError(t, err)
		require.Len(t, res, 1)
		assert.Equal(t, int64(1), count)
	})

	t.Run("happy path with order by email", func(t *testing.T) {
		m.read.ExpectQuery("-- name: SelectUsers").
			WithArgs(int32(1), int32(0), types.NullIDV7{}, pgtype.Text{}, personKind, db.FromString("email"), pgtype.Bool{}).
			WillReturnRows(pgxmock.NewRows(selectUsersColumns).
				AddRow(id1, "alice@example.com", nil, false, now, now, true, nil, nil, repository.UserKindPerson, int64(1)),
			).Times(1)

		res, count, err := i.List(t.Context(), users.ListParams{Limit: 1, Order: users.OrderEmail})
		require.NoError(t, err)
		require.Len(t, res, 1)
		assert.Equal(t, int64(1), count)
	})

	t.Run("happy path with order desc", func(t *testing.T) {
		m.read.ExpectQuery("-- name: SelectUsers").
			WithArgs(int32(1), int32(0), types.NullIDV7{}, pgtype.Text{}, personKind, db.FromString("role"), db.FromBool(true)).
			WillReturnRows(pgxmock.NewRows(selectUsersColumns).
				AddRow(id1, "alice@example.com", nil, false, now, now, true, nil, nil, repository.UserKindPerson, int64(1)),
			).Times(1)

		res, count, err := i.List(t.Context(), users.ListParams{Limit: 1, Order: users.OrderRole, OrderDesc: true})
		require.NoError(t, err)
		require.Len(t, res, 1)
		assert.Equal(t, int64(1), count)
	})

	t.Run("creation order does not set order param", func(t *testing.T) {
		m.read.ExpectQuery("-- name: SelectUsers").
			WithArgs(defaultSelectUsersArgs(1, 0)...).
			WillReturnRows(pgxmock.NewRows(selectUsersColumns).
				AddRow(id1, "alice@example.com", nil, false, now, now, true, nil, nil, repository.UserKindPerson, int64(1)),
			).Times(1)

		res, count, err := i.List(t.Context(), users.ListParams{Limit: 1, Order: users.OrderCreation})
		require.NoError(t, err)
		require.Len(t, res, 1)
		assert.Equal(t, int64(1), count)
	})

	t.Run("bots", func(t *testing.T) {
		m.read.ExpectQuery("-- name: SelectUsers").
			WithArgs(int32(1), int32(0), types.NullIDV7{}, pgtype.Text{},
				repository.NullUserKind{Valid: true, UserKind: repository.UserKindBot}, pgtype.Text{}, pgtype.Bool{}).
			WillReturnRows(pgxmock.NewRows(selectUsersColumns).
				AddRow(id1, "bot@example.com", nil, false, now, now, true, nil, nil, repository.UserKindBot, int64(1)),
			).Times(1)

		res, count, err := i.List(t.Context(), users.ListParams{Limit: 1, Bots: true})
		require.NoError(t, err)
		require.Len(t, res, 1)
		assert.True(t, res[0].Bot())
		assert.Equal(t, int64(1), count)
	})

	t.Run("db error", func(t *testing.T) {
		m.read.ExpectQuery("-- name: SelectUsers").
			WithArgs(defaultSelectUsersArgs(20, 0)...).
			WillReturnError(assert.AnError)

		res, count, err := i.List(t.Context(), users.ListParams{Limit: 20})
		require.ErrorIs(t, err, db.ErrDB)
		assert.Empty(t, res)
		assert.Equal(t, int64(0), count)
	})
}
