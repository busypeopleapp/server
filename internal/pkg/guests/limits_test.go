package guests_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_CountInvitations(t *testing.T) {
	ws, user := types.NewIDV7Random(), types.NewIDV7Random()
	start := func(t *testing.T) (*guests.Instance, pgxmock.PgxConnIface, pgx.Tx) {
		t.Helper()
		i, m := getInstance(t)
		m.limits(10, 20)
		m.write.ExpectBegin()
		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)
		return i, m.write, tx
	}
	counted := func(write pgxmock.PgxConnIface, member, workspace int64) {
		write.ExpectExec("-- name: LockGuestInvitations").WithArgs(ws).WillReturnResult(pgxmock.NewResult("SELECT", 1))
		write.ExpectQuery("-- name: CountGuestInvitations").WithArgs(user, ws).
			WillReturnRows(write.NewRows([]string{"member", "workspace"}).AddRow(member, workspace))
	}

	t.Run("counts up to the limits", func(t *testing.T) {
		i, write, tx := start(t)
		counted(write, 7, 17)
		write.ExpectExec("-- name: AddGuestInvitations").WithArgs(ws, user, int32(3)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		require.NoError(t, i.CountInvitations(t.Context(), tx, ws, user, 3))
	})

	t.Run("nobody invited counts nothing", func(t *testing.T) {
		i, _, tx := start(t)
		require.NoError(t, i.CountInvitations(t.Context(), tx, ws, user, 0))
	})

	t.Run("past a member's limit, or the workspace's", func(t *testing.T) {
		for _, c := range []struct {
			member, workspace int64
			want              guests.LimitError
		}{
			{8, 8, guests.LimitError{Limit: 10}},
			{0, 18, guests.LimitError{Workspace: true, Limit: 20}},
		} {
			i, write, tx := start(t)
			counted(write, c.member, c.workspace)
			var limit *guests.LimitError
			require.ErrorAs(t, i.CountInvitations(t.Context(), tx, ws, user, 3), &limit)
			assert.Equal(t, c.want, *limit)
			assert.Contains(t, limit.Error(), "today")
		}
	})

	t.Run("database error", func(t *testing.T) {
		i, write, tx := start(t)
		write.ExpectExec("-- name: LockGuestInvitations").WithArgs(ws).WillReturnError(errors.New("boom"))
		require.Error(t, i.CountInvitations(t.Context(), tx, ws, user, 1))
	})
}

func Test_Instance_CountInvitations_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, "20261217100716_create_calendars_external_attendees.sql")
	ws, ann, bob := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	_, err := tx.Exec(t.Context(), `INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Acme', $2)`, ws, ws.String())
	require.NoError(t, err)
	for _, u := range []types.IDV7{ann, bob} {
		_, err = tx.Exec(
			t.Context(),
			`INSERT INTO users (id, email, instance_admin, active) VALUES ($1, $2, FALSE, TRUE)`,
			u,
			u.String()+"@busy.test",
		)
		require.NoError(t, err)
	}
	m := getMocks(t)
	m.limits(10, 15)
	i := m.instance(db.NewDB(tx, tx))
	count := func(user types.IDV7, n int) error { return i.CountInvitations(t.Context(), tx, ws, user, n) }

	require.NoError(t, count(ann, 4))
	require.NoError(t, count(ann, 6), "up to the limit")
	var limit *guests.LimitError
	require.ErrorAs(t, count(ann, 1), &limit)
	assert.False(t, limit.Workspace)
	require.NoError(t, count(bob, 5), "each member has their own")
	require.ErrorAs(t, count(bob, 1), &limit)
	assert.True(t, limit.Workspace)

	_, err = tx.Exec(t.Context(), `UPDATE guests_invitations_sent SET day = day - 1 WHERE workspace = $1`, ws)
	require.NoError(t, err)
	require.NoError(t, count(ann, 10), "a new day")
}
