package home_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/resources/home"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_Team(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	in := func(t *testing.T) home.TeamInput {
		t.Helper()
		return home.TeamInput{AuthenticatedWorkspaceUser: wsUser(t, ws, me, false)}
	}

	t.Run("groups, projects and people, as member summaries", func(t *testing.T) {
		r, m := getInstance(t)
		ada := workspaces.WorkspaceMember{UserID: types.NewIDV7Random(), Email: "ada@x.test", FirstName: "Ada",
			Active: true, HasPassword: true}
		group, project := types.NewIDV7Random(), types.NewIDV7Random()
		m.workspaces.On("Team", mock.Anything, ws, me).Return(workspaces.Team{
			Groups: []workspaces.TeamGroup{{ID: group, Name: "Design", MembersCount: 140,
				Members: []workspaces.WorkspaceMember{ada}}},
			Projects: []workspaces.TeamProject{{ID: project, Slug: "apollo", Name: "Apollo", MembersCount: 2,
				Members: []workspaces.WorkspaceMember{ada}}},
			People: []workspaces.WorkspaceMember{ada},
		}, nil).Once()

		resp, err := r.HandleGetTeam(t.Context(), in(t))
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		out, ok := resp.Response.(home.TeamOutput)
		require.True(t, ok)
		require.Len(t, out.Groups, 1)
		assert.Equal(t, uint64(140), out.Groups[0].MembersCount)
		assert.Equal(t, "Design", out.Groups[0].Name)
		require.Len(t, out.Groups[0].Members, 1)
		assert.Equal(t, ada.UserID, out.Groups[0].Members[0].UserID)
		assert.Equal(t, "active", out.Groups[0].Members[0].Account)
		require.Len(t, out.Projects, 1)
		assert.Equal(t, "apollo", out.Projects[0].Slug)
		require.Len(t, out.People, 1)
		assert.Equal(t, "Ada", out.People[0].FirstName)
	})

	t.Run("no team: empty lists", func(t *testing.T) {
		r, m := getInstance(t)
		m.workspaces.On("Team", mock.Anything, ws, me).Return(workspaces.Team{
			Groups: []workspaces.TeamGroup{}, Projects: []workspaces.TeamProject{},
			People: []workspaces.WorkspaceMember{},
		}, nil).Once()
		resp, err := r.HandleGetTeam(t.Context(), in(t))
		require.NoError(t, err)
		out, ok := resp.Response.(home.TeamOutput)
		require.True(t, ok)
		assert.NotNil(t, out.Groups)
		assert.NotNil(t, out.Projects)
		assert.NotNil(t, out.People)
	})

	t.Run("a failure is a server error", func(t *testing.T) {
		r, m := getInstance(t)
		m.workspaces.On("Team", mock.Anything, ws, me).Return(workspaces.Team{}, errors.New("boom")).Once()
		_, err := r.HandleGetTeam(t.Context(), in(t))
		require.ErrorContains(t, err, "failed to read the team")
	})
}
