package workspaces_test

import (
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/pkg/types"
)

var membershipColumns = []string{"id", "slug", "is_admin", "added_on"}

func Test_Instance_GetUserWorkspaceMemberships(t *testing.T) {
	t.Run("happy path with results", func(t *testing.T) {
		i, m := getInstance(t)

		userID := types.NewIDV7Random()
		wsID := types.NewIDV7Random()
		since := time.Now()

		m.read.ExpectQuery("-- name: SelectUserWorkspaceMemberships").
			WithArgs(userID).
			WillReturnRows(pgxmock.NewRows(membershipColumns).
				AddRow(wsID, "my-workspace", true, since),
			).Times(1)

		res, err := i.GetUserWorkspaceMemberships(t.Context(), userID)
		require.NoError(t, err)
		require.Len(t, res, 1)
		assert.Equal(t, wsID, res[0].ID)
		assert.Equal(t, "my-workspace", res[0].Slug)
		assert.True(t, res[0].IsAdmin)
		assert.Equal(t, since, res[0].Since)
	})

	t.Run("happy path multiple memberships", func(t *testing.T) {
		i, m := getInstance(t)

		userID := types.NewIDV7Random()
		ws1 := types.NewIDV7Random()
		ws2 := types.NewIDV7Random()
		now := time.Now()

		m.read.ExpectQuery("-- name: SelectUserWorkspaceMemberships").
			WithArgs(userID).
			WillReturnRows(pgxmock.NewRows(membershipColumns).
				AddRow(ws1, "first-ws", false, now).
				AddRow(ws2, "second-ws", true, now),
			).Times(1)

		res, err := i.GetUserWorkspaceMemberships(t.Context(), userID)
		require.NoError(t, err)
		require.Len(t, res, 2)
		assert.Equal(t, "first-ws", res[0].Slug)
		assert.False(t, res[0].IsAdmin)
		assert.Equal(t, "second-ws", res[1].Slug)
		assert.True(t, res[1].IsAdmin)
	})

	t.Run("happy path no results", func(t *testing.T) {
		i, m := getInstance(t)

		userID := types.NewIDV7Random()

		m.read.ExpectQuery("-- name: SelectUserWorkspaceMemberships").
			WithArgs(userID).
			WillReturnRows(pgxmock.NewRows(membershipColumns)).Times(1)

		res, err := i.GetUserWorkspaceMemberships(t.Context(), userID)
		require.NoError(t, err)
		assert.Empty(t, res)
	})

	t.Run("database error", func(t *testing.T) {
		i, m := getInstance(t)

		userID := types.NewIDV7Random()

		m.read.ExpectQuery("-- name: SelectUserWorkspaceMemberships").
			WithArgs(userID).
			WillReturnError(assert.AnError)

		res, err := i.GetUserWorkspaceMemberships(t.Context(), userID)
		require.ErrorIs(t, err, db.ErrDB)
		assert.Nil(t, res)
	})
}
