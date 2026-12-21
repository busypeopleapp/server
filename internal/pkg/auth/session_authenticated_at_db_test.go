package auth_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_SessionAuthenticatedAt_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, deviceMigration, nameMigration, deviceNameMigration)
	ctx := context.Background()
	user := types.NewIDV7Random()
	_, err := tx.Exec(ctx, `INSERT INTO users (id, email, instance_admin, active) VALUES ($1, $2, FALSE, TRUE)`,
		user, user.String()+"@sessions.test")
	require.NoError(t, err)
	q := repository.New(tx)
	insert := func(t *testing.T, authenticatedAt time.Time) *repository.Session {
		t.Helper()
		sess, errInsert := q.InsertSession(ctx, &repository.InsertSessionParams{
			User: user, Expiration: time.Now().Add(time.Hour), Long: true, Method: "google",
			ClientKind: "desktop", AuthenticatedAt: authenticatedAt,
		})
		require.NoError(t, errInsert)
		return sess
	}

	t.Run("an app session handed by a browser confirmed 10 minutes ago is not recent", func(t *testing.T) {
		confirmed := time.Now().Add(-10 * time.Minute)
		sess := insert(t, confirmed)
		assert.WithinDuration(t, confirmed, sess.AuthenticatedAt, time.Millisecond)
		assert.False(t, auth.RecentlyAuthenticated(sess, time.Now()))
	})

	t.Run("one handed right after the browser confirmed is recent", func(t *testing.T) {
		sess := insert(t, time.Now())
		assert.True(t, auth.RecentlyAuthenticated(sess, time.Now()))
	})

	t.Run("a browser's confirmation makes the session recent from then", func(t *testing.T) {
		sess := insert(t, time.Now().Add(-time.Hour))
		confirmed := time.Now().Add(-time.Minute)
		updated, errUpdate := q.UpdateSessionAuthenticatedAt(ctx, &repository.UpdateSessionAuthenticatedAtParams{
			ID: sess.ID, AuthenticatedAt: confirmed,
		})
		require.NoError(t, errUpdate)
		assert.WithinDuration(t, confirmed, updated.AuthenticatedAt, time.Millisecond)
		assert.True(t, auth.RecentlyAuthenticated(updated, time.Now()))
	})

	t.Run("an older confirmation never makes the session less recent", func(t *testing.T) {
		now := time.Now()
		sess := insert(t, now)
		updated, errUpdate := q.UpdateSessionAuthenticatedAt(ctx, &repository.UpdateSessionAuthenticatedAtParams{
			ID: sess.ID, AuthenticatedAt: now.Add(-time.Hour),
		})
		require.NoError(t, errUpdate)
		assert.WithinDuration(t, now, updated.AuthenticatedAt, time.Millisecond)
	})
}
