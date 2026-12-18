package workspaces_test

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

// deletedAtMigration adds the deletion date of workspaces.
const deletedAtMigration = "20261207080927_add_deleted_at_to_workspaces.sql"

func Test_DeletedWorkspaces_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, deletedAtMigration)
	ctx := context.Background()
	q := repository.New(tx)

	ws := types.NewIDV7Random()
	user := types.NewIDV7Random()
	_, err := tx.Exec(ctx, `INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Deleted', $2)`, ws, ws.String())
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `INSERT INTO users (id, email, instance_admin, active) VALUES ($1, $2, FALSE, TRUE)`,
		user, user.String()+"@example.com")
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `INSERT INTO users_workspaces ("user", workspace, active) VALUES ($1, $2, TRUE)`, user, ws)
	require.NoError(t, err)

	// Deleting hides it from members, not from instance admins' listing.
	row, err := q.SoftDeleteWorkspace(ctx, ws)
	require.NoError(t, err)
	require.True(t, row.DeletedAt.Valid)
	_, err = q.SoftDeleteWorkspace(ctx, ws)
	require.True(t, db.IsErrNotFound(err), "deleting twice changes no row")

	_, err = q.SelectWorkspaceByID(ctx, ws)
	require.True(t, db.IsErrNotFound(err))
	_, err = q.SelectWorkspaceBySlug(ctx, ws.String())
	require.True(t, db.IsErrNotFound(err))
	member, err := q.SelectWorkspaceIsMember(ctx, &repository.SelectWorkspaceIsMemberParams{Workspace: ws, User: user})
	require.NoError(t, err)
	assert.False(t, member)
	mine, err := q.SelectUserWorkspaces(ctx, user)
	require.NoError(t, err)
	assert.Empty(t, mine)
	listed, err := q.SelectWorkspaces(
		ctx,
		&repository.SelectWorkspacesParams{Slug: db.FromString(ws.String()), Limit: 10},
	)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.True(t, listed[0].Workspace.DeletedAt.Valid)

	// Not due yet: neither listed for the purge nor purged.
	past := time.Now().Add(-time.Hour)
	due, err := q.SelectWorkspacesToPurge(ctx, &repository.SelectWorkspacesToPurgeParams{Before: past, MaxCount: 100})
	require.NoError(t, err)
	assert.NotContains(t, due, ws)
	n, err := q.PurgeWorkspace(ctx, &repository.PurgeWorkspaceParams{ID: ws, Before: past})
	require.NoError(t, err)
	assert.Zero(t, n)

	// A restore refused once it is due, accepted before.
	_, err = q.RestoreWorkspace(ctx, &repository.RestoreWorkspaceParams{ID: ws, Since: time.Now().Add(time.Hour)})
	require.True(t, db.IsErrNotFound(err), "a workspace due for the purge is not restored")
	_, err = q.RestoreWorkspace(ctx, &repository.RestoreWorkspaceParams{ID: ws, Since: past})
	require.NoError(t, err)
	_, err = q.SelectWorkspaceByID(ctx, ws)
	require.NoError(t, err)

	// Deleted again and due: listed, then purged with its memberships.
	_, err = q.SoftDeleteWorkspace(ctx, ws)
	require.NoError(t, err)
	later := time.Now().Add(time.Hour)
	due, err = q.SelectWorkspacesToPurge(ctx, &repository.SelectWorkspacesToPurgeParams{Before: later, MaxCount: 100})
	require.NoError(t, err)
	assert.Contains(t, due, ws)
	n, err = q.PurgeWorkspace(ctx, &repository.PurgeWorkspaceParams{ID: ws, Before: later})
	require.NoError(t, err)
	assert.EqualValues(t, 1, n)
	_, err = q.SelectWorkspaceDeletedAt(ctx, ws)
	require.True(t, db.IsErrNotFound(err))
	var memberships int
	require.NoError(t, tx.QueryRow(ctx, `SELECT COUNT(*) FROM users_workspaces WHERE workspace = $1`, ws).
		Scan(&memberships))
	assert.Zero(t, memberships)
}
