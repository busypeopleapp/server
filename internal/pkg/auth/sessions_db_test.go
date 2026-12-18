package auth_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// deviceMigration adds the sessions' devices, last use included, which
// the sessions list orders by.
const deviceMigration = "20261212103446_add_device_to_sessions.sql"

// nameMigration adds the sessions' names, which the sessions list reads.
const nameMigration = "20261212124025_add_name_to_sessions.sql"

func Test_SessionsActiveByUser_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, deviceMigration, nameMigration)
	ctx := context.Background()
	user := types.NewIDV7Random()
	_, errUser := tx.Exec(ctx, `INSERT INTO users (id, email, instance_admin, active) VALUES ($1, $2, FALSE, TRUE)`,
		user, user.String()+"@sessions.test")
	require.NoError(t, errUser)

	now := time.Now()
	session := func(lastUsed, expiration time.Time) types.IDV7 {
		t.Helper()
		id := types.NewIDV7Random()
		_, err := tx.Exec(ctx, `INSERT INTO sessions (id, "user", expiration, last_used_at) VALUES ($1, $2, $3, $4)`,
			id, user, expiration, lastUsed)
		require.NoError(t, err)
		return id
	}
	// The current session was used the longest ago.
	current := session(now.Add(-3*time.Hour), now.Add(time.Hour))
	recent := session(now.Add(-time.Minute), now.Add(time.Hour))
	older := session(now.Add(-time.Hour), now.Add(time.Hour))
	session(now, now.Add(-time.Minute)) // expired: left out

	q := repository.New(tx)
	page := func(t *testing.T, off, lim int32) []types.IDV7 {
		t.Helper()
		rows, err := q.SelectSessionsActiveByUser(ctx, &repository.SelectSessionsActiveByUserParams{
			User: user, Current: current, Off: off, Lim: lim,
		})
		require.NoError(t, err)
		ids := make([]types.IDV7, 0, len(rows))
		for _, r := range rows {
			ids = append(ids, r.Session.ID)
		}
		return ids
	}

	t.Run("counts the active ones", func(t *testing.T) {
		total, err := q.CountSessionsActiveByUser(ctx, user)
		require.NoError(t, err)
		assert.Equal(t, int64(3), total)
	})

	t.Run("the current one first, then the most recently used", func(t *testing.T) {
		assert.Equal(t, []types.IDV7{current, recent, older}, page(t, 0, 20))
	})

	t.Run("pages follow each other", func(t *testing.T) {
		assert.Equal(t, []types.IDV7{current, recent}, page(t, 0, 2))
		assert.Equal(t, []types.IDV7{older}, page(t, 2, 2))
		assert.Empty(t, page(t, 3, 2))
	})
}
