package workspaces_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_Team(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	ada, bob := types.NewIDV7Random(), types.NewIDV7Random()
	design, apollo := types.NewIDV7Random(), types.NewIDV7Random()
	now := time.Now().UTC()
	member := func(rows *pgxmock.Rows, id types.IDV7, first string) {
		rows.AddRow(
			id,
			first+"@x.test",
			pgtype.Text{},
			false,
			now,
			now,
			true,
			nil,
			nil,
			repository.UserKindPerson,
			false,
			now,
			true,
			pgtype.Text{},
			pgtype.Text{Valid: true, String: first},
			pgtype.Text{},
			pgtype.Text{},
			pgtype.Text{},
			pgtype.Text{},
			nil,
			nil,
		)
	}

	t.Run("each team with its members, and the people, read at once", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.MatchExpectationsInOrder(false)
		m.read.ExpectQuery("-- name: SelectTeamGroups").WithArgs(me, ws).
			WillReturnRows(pgxmock.NewRows([]string{"id", "name", "members_count"}).AddRow(design, "Design", int64(140)))
		m.read.ExpectQuery("-- name: SelectTeamProjects").WithArgs(me, ws).
			WillReturnRows(pgxmock.NewRows([]string{"id", "slug", "name", "members_count"}).
				AddRow(apollo, "apollo", "Apollo", int64(1)))
		m.read.ExpectQuery("-- name: SelectTeamMembers").
			WithArgs(int64(workspaces.MaxTeamMembers), []types.IDV7{design}, []types.IDV7{apollo}, ws).
			WillReturnRows(pgxmock.NewRows([]string{"team", "user"}).
				AddRow(design, ada).AddRow(design, me).AddRow(apollo, bob))
		m.read.ExpectQuery("-- name: SelectTeamPeople").
			WithArgs(ws, int32(workspaces.MaxTeamPeople), []types.IDV7{design}, []types.IDV7{apollo}, me).
			WillReturnRows(pgxmock.NewRows([]string{"user"}).AddRow(ada).AddRow(bob))
		rows := m.read.NewRows(memberSingleColumns)
		member(rows, ada, "Ada")
		member(rows, bob, "Bob")
		member(rows, me, "Me")
		m.read.ExpectQuery("-- name: SelectWorkspaceMembersByIDs").
			WithArgs(ws, []types.IDV7{ada, bob, me}).WillReturnRows(rows)

		team, err := i.Team(t.Context(), ws, me)
		require.NoError(t, err)
		require.Len(t, team.Groups, 1)
		assert.Equal(t, int64(140), team.Groups[0].MembersCount)
		assert.Equal(t, []types.IDV7{ada, me}, userIDs(team.Groups[0].Members))
		require.Len(t, team.Projects, 1)
		assert.Equal(t, "apollo", team.Projects[0].Slug)
		assert.Equal(t, []types.IDV7{bob}, userIDs(team.Projects[0].Members))
		assert.Equal(t, []types.IDV7{ada, bob}, userIDs(team.People))
	})

	t.Run("no group or project: empty lists, no member query", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.MatchExpectationsInOrder(false)
		m.read.ExpectQuery("-- name: SelectTeamGroups").WithArgs(me, ws).
			WillReturnRows(pgxmock.NewRows([]string{"id", "name", "members_count"}))
		m.read.ExpectQuery("-- name: SelectTeamProjects").WithArgs(me, ws).
			WillReturnRows(pgxmock.NewRows([]string{"id", "slug", "name", "members_count"}))
		team, err := i.Team(t.Context(), ws, me)
		require.NoError(t, err)
		assert.Empty(t, team.Groups)
		assert.NotNil(t, team.Groups)
		assert.NotNil(t, team.Projects)
		assert.NotNil(t, team.People)
	})

	t.Run("a database error", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.MatchExpectationsInOrder(false)
		m.read.ExpectQuery("-- name: SelectTeamGroups").WithArgs(me, ws).WillReturnError(assert.AnError)
		m.read.ExpectQuery("-- name: SelectTeamProjects").WithArgs(me, ws).
			WillReturnRows(pgxmock.NewRows([]string{"id", "slug", "name", "members_count"})).Maybe()
		_, err := i.Team(t.Context(), ws, me)
		require.ErrorIs(t, err, db.ErrDB)
	})
}

// userIDs are the members' user ids.
func userIDs(members []workspaces.WorkspaceMember) []types.IDV7 {
	out := make([]types.IDV7, 0, len(members))
	for _, m := range members {
		out = append(out, m.UserID)
	}
	return out
}
