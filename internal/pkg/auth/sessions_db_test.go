package auth_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// deviceMigration adds the sessions' devices, last use included, which
// the sessions list orders by.
const deviceMigration = "20261212103446_add_device_to_sessions.sql"

// nameMigration adds the sessions' names, which the sessions list reads.
const nameMigration = "20261212124025_add_name_to_sessions.sql"

// deviceNameMigration adds the names of the sessions' devices.
const deviceNameMigration = "20261221103813_add_device_name_to_sessions.sql"

func Test_SessionsActiveByUser_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, deviceMigration, nameMigration, deviceNameMigration)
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

func Test_SessionsDeviceName_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, deviceMigration, nameMigration, deviceNameMigration)
	ctx := context.Background()
	user := types.NewIDV7Random()
	_, errUser := tx.Exec(ctx, `INSERT INTO users (id, email, instance_admin, active) VALUES ($1, $2, FALSE, TRUE)`,
		user, user.String()+"@sessions.test")
	require.NoError(t, errUser)
	q := repository.New(tx)
	insert := func(t *testing.T, deviceName string) *repository.Session {
		t.Helper()
		sess, err := q.InsertSession(ctx, &repository.InsertSessionParams{
			User: user, Expiration: time.Now().Add(time.Hour), Method: "password", ClientKind: "desktop",
			AuthenticatedAt: time.Now(), DeviceName: db.NullString(deviceName),
		})
		require.NoError(t, err)
		return sess
	}
	listed := func(t *testing.T, id types.IDV7) repository.Session {
		t.Helper()
		rows, err := q.SelectSessionsActiveByUser(ctx, &repository.SelectSessionsActiveByUserParams{
			User: user, Current: id, Off: 0, Lim: 20,
		})
		require.NoError(t, err)
		require.NotEmpty(t, rows)
		require.Equal(t, id, rows[0].Session.ID)
		return rows[0].Session
	}

	t.Run("a sign-in keeps the device's name, or none", func(t *testing.T) {
		named := insert(t, "Julien's MacBook Pro")
		assert.Equal(t, db.FromString("Julien's MacBook Pro"), named.DeviceName)
		assert.Equal(t, db.FromString("Julien's MacBook Pro"), listed(t, named.ID).DeviceName)
		unnamed := insert(t, "")
		assert.False(t, unnamed.DeviceName.Valid)
		assert.False(t, listed(t, unnamed.ID).DeviceName.Valid)
	})

	t.Run("a refresh renames the device, or leaves it without a name", func(t *testing.T) {
		sess := insert(t, "Julien's MacBook Pro")
		kept, err := q.UpdateSession(ctx, &repository.UpdateSessionParams{
			ID: sess.ID, Expiration: db.FromTime(time.Now().Add(2 * time.Hour)),
		})
		require.NoError(t, err)
		assert.Equal(t, db.FromString("Julien's MacBook Pro"), kept.DeviceName)
		renamed, err := q.UpdateSession(ctx, &repository.UpdateSessionParams{
			ID: sess.ID, DeviceName: db.FromString("Julien's MacBook Air"),
		})
		require.NoError(t, err)
		assert.Equal(t, db.FromString("Julien's MacBook Air"), renamed.DeviceName)
		assert.Equal(t, kept.Expiration, renamed.Expiration)
	})

	t.Run("naming the session leaves the device's name", func(t *testing.T) {
		sess := insert(t, "Julien's MacBook Pro")
		named, err := q.UpdateSessionName(ctx, &repository.UpdateSessionNameParams{
			ID: sess.ID, Name: db.FromString("Work laptop"),
		})
		require.NoError(t, err)
		assert.Equal(t, db.FromString("Work laptop"), named.Name)
		assert.Equal(t, db.FromString("Julien's MacBook Pro"), named.DeviceName)
		cleared, err := q.UpdateSessionName(ctx, &repository.UpdateSessionNameParams{ID: sess.ID})
		require.NoError(t, err)
		assert.False(t, cleared.Name.Valid)
		assert.Equal(t, db.FromString("Julien's MacBook Pro"), cleared.DeviceName)
	})
}

func Test_DeviceNameMigration_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, deviceMigration, nameMigration, deviceNameMigration)
	ctx := context.Background()
	column := func(t *testing.T) (bool, bool) {
		t.Helper()
		var exists, nullable bool
		err := tx.QueryRow(ctx, `SELECT COUNT(*) > 0, COALESCE(BOOL_OR(is_nullable = 'YES'), FALSE)
			FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = 'sessions' AND column_name = 'device_name'`,
		).Scan(&exists, &nullable)
		require.NoError(t, err)
		return exists, nullable
	}

	// Up: a nullable column, so the sessions open before it have none.
	exists, nullable := column(t)
	assert.True(t, exists)
	assert.True(t, nullable)

	// Down drops it.
	testhelpers.RunMigrationDown(t, tx, deviceNameMigration)
	exists, _ = column(t)
	assert.False(t, exists)
}
