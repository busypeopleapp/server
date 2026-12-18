package projects_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_SearchMembers_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, "20261201140000_add_members_search.sql",
		"20261202090000_add_users_workspaces_position.sql", "20261203142450_add_member_pictures.sql")
	ctx := context.Background()
	ws, project := types.NewIDV7Random(), types.NewIDV7Random()
	_, err := tx.Exec(ctx, `INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Search', $2)`, ws, ws.String())
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `INSERT INTO projects (id, name, workspace, slug) VALUES ($1, 'Search', $2, 'search')`,
		project, ws)
	require.NoError(t, err)
	// seed adds a workspace member with workspace names, to the project
	// unless `outside`; admins are first without a text.
	seed := func(email, first, last, nickname string, admin, outside bool) {
		id := types.NewIDV7Random()
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO users (id, email, instance_admin, active) VALUES ($1, $2, FALSE, TRUE)`, []any{id, email}},
			{`INSERT INTO users_workspaces ("user", workspace, active) VALUES ($1, $2, TRUE)`, []any{id, ws}},
			{`INSERT INTO users_names ("user", workspace, first_name, last_name, nickname)
				VALUES ($1, $2, $3, $4, NULLIF($5, ''))`, []any{id, ws, first, last, nickname}},
		} {
			_, err = tx.Exec(ctx, q.sql, q.args...)
			require.NoError(t, err)
		}
		if !outside {
			_, err = tx.Exec(ctx, `INSERT INTO users_projects ("user", project, is_admin) VALUES ($1, $2, $3)`,
				id, project, admin)
			require.NoError(t, err)
		}
	}
	seed("julien@busy.test", "Julien", "Crouzet", "", false, false)
	seed("jerome@xq.test", "Jérôme", "Martin", "Jéjé", false, false)
	seed("anne@busy.test", "Anne", "Abcrou", "", true, false)
	seed("paul@busy.test", "Paul", "De Crousaz", "", false, false)
	seed("other@busy.test", "Julien", "Crouzet-Outside", "", false, true)

	i, _ := getInstance(t)
	search := func(t *testing.T, text string) []string {
		t.Helper()
		params := projects.SearchMembersParams{Project: project, Workspace: ws, Limit: 20}
		if text != "" {
			params.Text = &text
		}
		out, _, errSearch := i.SearchMembers(t.Context(), params, tx)
		require.NoError(t, errSearch)
		emails := make([]string, 0, len(out))
		for _, m := range out {
			emails = append(emails, m.Email)
		}
		return emails
	}

	t.Run("non-members are left out", func(t *testing.T) {
		assert.Equal(t, []string{"julien@busy.test"}, search(t, "julien"))
	})

	t.Run("each field, words across fields, accents and case", func(t *testing.T) {
		assert.Equal(t, []string{"jerome@xq.test"}, search(t, "jeje"))
		assert.Equal(t, []string{"jerome@xq.test"}, search(t, "xq."))
		assert.Equal(t, []string{"julien@busy.test"}, search(t, "crou JULIEN"))
		assert.Equal(t, []string{"jerome@xq.test"}, search(t, "Jérô martin"))
	})

	t.Run("prefix matches first, by name, instead of admins first", func(t *testing.T) {
		assert.Equal(t, []string{"julien@busy.test", "paul@busy.test", "anne@busy.test"}, search(t, "crou"))
		assert.Equal(t, "anne@busy.test", search(t, "")[0], "without a text, admins first")
	})
}
