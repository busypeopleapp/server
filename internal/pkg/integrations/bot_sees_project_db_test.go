package integrations_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// Test_IntegrationBotSeesProject_SQL checks a bot sees projects as a plain
// member does, through the effective members (projects_members): the
// projects of a group it is a member of, private ones included.
func Test_IntegrationBotSeesProject_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, "20261213113700_create_projects_groups.sql")
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := tx.Exec(ctx, sql, args...)
		require.NoError(t, err)
	}
	ws, bot, group, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random()
	inGroup, outside, public, own := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random()
	exec(`INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Bots', $2)`, ws, ws.String())
	exec(`INSERT INTO users (id, email, instance_admin, active, kind) VALUES ($1, $2, FALSE, TRUE, 'bot')`,
		bot, bot.String()+"@bot.test")
	exec(`INSERT INTO users_workspaces ("user", workspace, active) VALUES ($1, $2, TRUE)`, bot, ws)
	for _, g := range []types.IDV7{group, other} {
		exec(`INSERT INTO projects_groups (id, workspace, name, slug, private) VALUES ($1, $2, $3, $3, TRUE)`,
			g, ws, g.String())
	}
	exec(`INSERT INTO projects_groups_members ("group", "user") VALUES ($1, $2)`, group, bot)
	for _, p := range []struct {
		id      types.IDV7
		group   *types.IDV7
		private bool
	}{
		{inGroup, &group, true},
		{outside, &other, true},
		{public, &other, false},
		{own, nil, true},
	} {
		exec(`INSERT INTO projects (id, name, workspace, slug, private, project_group) VALUES ($1, $2, $3, $2, $4, $5)`,
			p.id, p.id.String(), ws, p.private, p.group)
	}
	exec(`INSERT INTO users_projects ("user", project) VALUES ($1, $2)`, bot, own)

	q := repository.New(tx)
	sees := func(t *testing.T, project types.IDV7) bool {
		t.Helper()
		ok, err := q.IntegrationBotSeesProject(ctx, &repository.IntegrationBotSeesProjectParams{
			Project: project, Workspace: ws, Bot: bot,
		})
		require.NoError(t, err)
		return ok
	}

	t.Run("a private project of a group the bot is a member of", func(t *testing.T) {
		assert.True(t, sees(t, inGroup))
	})

	t.Run("a private project of another group", func(t *testing.T) {
		assert.False(t, sees(t, outside))
	})

	t.Run("a public project of another group", func(t *testing.T) {
		assert.True(t, sees(t, public))
	})

	t.Run("a private project the bot is a member of", func(t *testing.T) {
		assert.True(t, sees(t, own))
	})

	t.Run("no longer once its group leaves the bot out", func(t *testing.T) {
		exec(`DELETE FROM projects_groups_members WHERE "group" = $1 AND "user" = $2`, group, bot)
		assert.False(t, sees(t, inGroup))
	})

	t.Run("nor once the project leaves the group", func(t *testing.T) {
		exec(`INSERT INTO projects_groups_members ("group", "user") VALUES ($1, $2)`, group, bot)
		exec(`UPDATE projects SET project_group = NULL WHERE id = $1`, inGroup)
		assert.False(t, sees(t, inGroup))
	})
}
