package repository_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

const startHereTeamsMigration = "20261201220000_create_documents_start_here_teams.sql"

func TestTeamStartHere_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, startHereTeamsMigration)
	s := seed{t, tx}
	admin, me := s.user(), s.user()
	ws := s.workspace(admin, me)
	q := repository.New(tx)
	page := func(name string) types.IDV7 {
		id := types.NewIDV7Random()
		s.exec(`INSERT INTO documents (id, name, workspace, profile, restricted, created_by)
			VALUES ($1, $2, $3, 'page', FALSE, $4)`, id, name, ws, admin)
		s.exec(`INSERT INTO documents_acl (workspace, document, principal, level)
			VALUES ($1, $2, 'workspace_members', 'view')`, ws, id)
		return id
	}
	pin := func(team types.IDV7, group bool, doc types.IDV7, limit int32) bool {
		t.Helper()
		p := &repository.PinTeamStartHereParams{
			Team: team, Document: doc, Workspace: ws, PinnedBy: types.NewNullIDV7FromIDV7(&admin), Max: limit,
		}
		if group {
			p.GroupID = types.NewNullIDV7FromIDV7(&team)
		} else {
			p.ProjectID = types.NewNullIDV7FromIDV7(&team)
		}
		pinned, err := q.PinTeamStartHere(t.Context(), p)
		require.NoError(t, err)
		return pinned.Bool
	}
	list := func(team types.IDV7) []string {
		t.Helper()
		rows, err := q.SelectTeamStartHere(t.Context(), &repository.SelectTeamStartHereParams{
			Team: team, Workspace: ws, Viewer: me,
		})
		require.NoError(t, err)
		names := make([]string, 0, len(rows))
		for _, r := range rows {
			names = append(names, r.Name)
		}
		return names
	}
	home := func() []string {
		t.Helper()
		rows, err := q.SelectHomeStartHere(
			t.Context(),
			&repository.SelectHomeStartHereParams{Workspace: ws, Viewer: me},
		)
		require.NoError(t, err)
		out := make([]string, 0, len(rows))
		for _, r := range rows {
			out = append(out, r.Kind+":"+r.TeamName+":"+r.Document.Name)
		}
		return out
	}

	welcome, tools, style, plan, roadmap := page("Welcome"), page("Tools"), page("Style"), page("Plan"), page("Roadmap")
	zeta, alpha := s.group(ws, "Zeta", me), s.group(ws, "alpha", me)
	notMine := s.group(ws, "Not mine", admin)
	apollo := s.project(ws, "Apollo", false, me)
	archived := s.project(ws, "Archived", true, me)
	s.exec(`INSERT INTO documents_start_here (workspace, document, position) VALUES ($1, $2, 0)`, ws, welcome)

	require.True(t, pin(zeta, true, style, 50))
	require.True(t, pin(zeta, true, welcome, 50))
	require.True(t, pin(alpha, true, tools, 50))
	require.True(t, pin(notMine, true, plan, 50))
	require.True(t, pin(apollo, false, roadmap, 50))
	require.True(t, pin(apollo, false, tools, 50))
	require.True(t, pin(archived, false, plan, 50))
	require.True(t, pin(zeta, true, style, 50), "pinned already: stays where it is")

	t.Run("a team's list, in pin order; the limit refuses a new page only", func(t *testing.T) {
		assert.Equal(t, []string{"Style", "Welcome"}, list(zeta))
		assert.Equal(t, []string{"Roadmap", "Tools"}, list(apollo))
		assert.False(t, pin(zeta, true, plan, 2))
		assert.True(t, pin(zeta, true, style, 2))
	})

	t.Run("home: workspace, groups by name, projects by name; mine only, not archived", func(t *testing.T) {
		assert.Equal(t, []string{
			"workspace::Welcome",
			"group:alpha:Tools",
			"group:Zeta:Style", "group:Zeta:Welcome",
			"project:Apollo:Roadmap", "project:Apollo:Tools",
		}, home())
	})

	t.Run("a trashed page leaves the lists, and comes back when restored", func(t *testing.T) {
		s.exec(`UPDATE documents SET trashed_at = $1 WHERE id = $2`, time.Now(), style)
		assert.Equal(t, []string{"Welcome"}, list(zeta))
		all, err := q.SelectTeamStartHereAll(t.Context(), zeta)
		require.NoError(t, err)
		assert.Len(t, all, 2, "every pinned page, trashed included")
		s.exec(`UPDATE documents SET trashed_at = NULL WHERE id = $1`, style)
		assert.Equal(t, []string{"Style", "Welcome"}, list(zeta))
	})

	t.Run("reordered, and unpinned", func(t *testing.T) {
		require.NoError(t, q.SetTeamStartHereOrder(t.Context(), &repository.SetTeamStartHereOrderParams{
			Team: zeta, Documents: []types.IDV7{welcome, style},
		}))
		assert.Equal(t, []string{"Welcome", "Style"}, list(zeta))
		require.NoError(t, q.UnpinTeamStartHere(t.Context(), &repository.UnpinTeamStartHereParams{
			Team: zeta, Document: welcome,
		}))
		assert.Equal(t, []string{"Style"}, list(zeta))
	})

	t.Run("deleting a group or a project drops its list", func(t *testing.T) {
		s.exec(`DELETE FROM workspaces_groups WHERE id = $1`, alpha)
		s.exec(`DELETE FROM projects WHERE id = $1`, apollo)
		ids, err := q.SelectTeamStartHereIDs(t.Context(), alpha)
		require.NoError(t, err)
		assert.Empty(t, ids)
		ids, err = q.SelectTeamStartHereIDs(t.Context(), apollo)
		require.NoError(t, err)
		assert.Empty(t, ids)
	})
}
