package users_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// Test_Instance_List_Workspace_SQL covers the workspace filter: its
// current members only.
func Test_Instance_List_Workspace_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := tx.Exec(t.Context(), sql, args...)
		require.NoError(t, err)
	}
	ws, elsewhere := types.NewIDV7Random(), types.NewIDV7Random()
	for _, id := range []types.IDV7{ws, elsewhere} {
		exec(`INSERT INTO workspaces (id, name, slug) VALUES ($1, 'W', $2)`, id, id.String())
	}
	user := func(workspace types.IDV7, active bool) types.IDV7 {
		id := types.NewIDV7Random()
		exec(`INSERT INTO users (id, email, instance_admin, active) VALUES ($1, $2, FALSE, FALSE)`,
			id, id.String()+"@list.test")
		exec(`INSERT INTO users_workspaces ("user", workspace, active) VALUES ($1, $2, $3)`, id, workspace, active)
		return id
	}
	// Invited, without a password yet: a member, though the account is not active.
	member := user(ws, true)
	left := user(ws, false)
	user(elsewhere, true)

	i, _ := getInstance(t)
	list, total, err := i.List(t.Context(), users.ListParams{Workspace: types.NewNullIDV7FromIDV7(&ws), Limit: 10}, tx)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, member, list[0].ID())
	assert.Equal(t, int64(1), total)

	// Without the filter, who left is still a user of the instance.
	email := left.String()
	list, _, err = i.List(t.Context(), users.ListParams{Email: &email, Limit: 10}, tx)
	require.NoError(t, err)
	assert.Len(t, list, 1)
}
