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

// named creates a user with instance names.
func (s seed) named(first, last string) types.IDV7 {
	id := s.user()
	s.exec(`INSERT INTO users_names ("user", first_name, last_name) VALUES ($1, $2, $3)`, id, first, last)
	return id
}

// group creates a group of a workspace with these members.
func (s seed) group(ws types.IDV7, name string, members ...types.IDV7) types.IDV7 {
	id := types.NewIDV7Random()
	s.exec(`INSERT INTO workspaces_groups (id, workspace, name) VALUES ($1, $2, $3)`, id, ws, name)
	for _, m := range members {
		s.exec(`INSERT INTO workspaces_groups_members ("group", "user") VALUES ($1, $2)`, id, m)
	}
	return id
}

// project creates a project of a workspace with these members.
func (s seed) project(ws types.IDV7, name string, archived bool, members ...types.IDV7) types.IDV7 {
	id := types.NewIDV7Random()
	var archivedAt *time.Time
	if archived {
		archivedAt = new(time.Now())
	}
	s.exec(`INSERT INTO projects (id, name, workspace, slug, archived_at) VALUES ($1, $2, $3, $4, $5)`,
		id, name, ws, "p-"+id.String(), archivedAt)
	for _, m := range members {
		s.exec(`INSERT INTO users_projects ("user", project) VALUES ($1, $2)`, m, id)
	}
	return id
}

func TestTeam_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	s := seed{t, tx}
	me := s.named("Me", "Newcomer")
	ada, bob, cyd, gone := s.named("Ada", "Lovelace"), s.named("Bob", "Babbage"), s.named("Cyd", "Charisse"),
		s.named("Gone", "Away")
	outsider := s.named("Out", "Sider")
	ws := s.workspace(me, ada, bob, cyd, gone)
	s.exec(`UPDATE users_workspaces SET active = FALSE WHERE "user" = $1 AND workspace = $2`, gone, ws)
	other := s.workspace(outsider)
	q := repository.New(tx)

	design := s.group(ws, "design", me, ada, bob, gone)
	ops := s.group(ws, "Ops", me, cyd)
	s.group(ws, "Not mine", ada)
	s.group(other, "Elsewhere", outsider)
	apollo := s.project(ws, "Apollo", false, me, ada)
	s.project(ws, "Archived", true, me, ada, bob)
	s.project(ws, "Not mine", false, bob)

	t.Run("my groups and projects not archived, by name, counting active members", func(t *testing.T) {
		groups, err := q.SelectTeamGroups(t.Context(), &repository.SelectTeamGroupsParams{UserID: me, Workspace: ws})
		require.NoError(t, err)
		require.Len(t, groups, 2)
		assert.Equal(t, []types.IDV7{design, ops}, []types.IDV7{groups[0].ID, groups[1].ID})
		assert.Equal(t, int64(3), groups[0].MembersCount, "the inactive member is not counted")
		projects, err := q.SelectTeamProjects(
			t.Context(),
			&repository.SelectTeamProjectsParams{UserID: me, Workspace: ws},
		)
		require.NoError(t, err)
		require.Len(t, projects, 1)
		assert.Equal(t, apollo, projects[0].ID)
		assert.Equal(t, int64(2), projects[0].MembersCount)
	})

	t.Run("members by name, capped for each team", func(t *testing.T) {
		rows, err := q.SelectTeamMembers(t.Context(), &repository.SelectTeamMembersParams{
			MaxMembers: 2, Groups: []types.IDV7{design, ops}, Projects: []types.IDV7{apollo}, Workspace: ws,
		})
		require.NoError(t, err)
		byTeam := map[types.IDV7][]types.IDV7{}
		for _, r := range rows {
			byTeam[r.Team] = append(byTeam[r.Team], r.User)
		}
		assert.Equal(t, []types.IDV7{bob, ada}, byTeam[design], "Babbage, Lovelace; Newcomer past the cap")
		assert.Equal(t, []types.IDV7{cyd, me}, byTeam[ops])
		assert.Equal(t, []types.IDV7{ada, me}, byTeam[apollo])
	})

	t.Run("people: most shared first, then by name, me left out", func(t *testing.T) {
		people, err := q.SelectTeamPeople(t.Context(), &repository.SelectTeamPeopleParams{
			Workspace: ws, MaxPeople: 20, Groups: []types.IDV7{design, ops}, Projects: []types.IDV7{apollo}, UserID: me,
		})
		require.NoError(t, err)
		assert.Equal(t, []types.IDV7{ada, bob, cyd}, people, "Ada shares two teams; then Babbage, Charisse")
		people, err = q.SelectTeamPeople(t.Context(), &repository.SelectTeamPeopleParams{
			Workspace: ws, MaxPeople: 1, Groups: []types.IDV7{design, ops}, Projects: []types.IDV7{apollo}, UserID: me,
		})
		require.NoError(t, err)
		assert.Equal(t, []types.IDV7{ada}, people)
	})
}
