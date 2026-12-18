package workspaces_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/groups"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
)

func Test_Resource_GetPrincipals(t *testing.T) {
	user := types.NewIDV7Random()

	t.Run("searches every kind by name", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		ws.On("IsAdmin", mock.Anything, user).Return(false, nil).Once()
		r, m := getInstance(t)
		alice, design, apollo, channel := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
			types.NewIDV7Random()
		m.ws.On("MembersCount", mock.Anything, wsID).Return(int64(12), nil).Once()
		m.ws.On("SearchMembers", mock.Anything, wsPkg.SearchMembersParams{
			Workspace: wsID, Text: new("ap"), Order: wsPkg.MembersOrderName, Limit: 5,
		}).Return([]wsPkg.WorkspaceMember{{UserID: alice, FirstName: "Apolline", Active: true}}, int64(1), nil).Once()
		m.groups.On("List", mock.Anything, groups.ListParams{Workspace: wsID, Text: new("ap"), Limit: 5}).
			Return([]groups.Group{{ID: design, Name: "Apps", MembersCount: 3}}, int64(1), nil).Once()
		p := projectsMocks.NewProject(t)
		p.On("ID").Return(apollo)
		p.On("Name").Return("Apollo")
		p.On("LucideIcon").Return("")
		p.On("Private").Return(true)
		p.On("MemberCount").Return(int64(4))
		p.On("AdminCount").Return(int64(1))
		m.projects.On("List", mock.Anything, projects.ListParams{
			Workspace: wsID, Name: new("ap"), Caller: user, Limit: 5,
		}).Return([]projects.Project{p}, int64(1), nil).Once()
		m.chats.On("SearchGrantable", mock.Anything, wsID, user, "ap", int32(5)).Return([]chats.Chat{{
			ID: channel, Kind: repository.ChatKindChannel, Visibility: repository.ChatVisibilityPublic,
			Name: "apps", MembersCount: 7,
		}}, nil).Once()

		in := workspaces.GetPrincipalsInput{Query: "ap", Limit: 5, WorkspaceID: wsID, Workspace: ws}
		in.Session.User = user
		resp, err := r.HandleGetPrincipals(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(workspaces.PrincipalsOutput)
		require.True(t, ok)
		assert.Equal(t, int64(12), out.WorkspaceMembersCount)
		require.Len(t, out.Members, 1)
		assert.Equal(t, alice, out.Members[0].UserID)
		require.Len(t, out.Groups, 1)
		assert.Equal(t, int64(3), out.Groups[0].MembersCount)
		require.Len(t, out.Projects, 1)
		assert.True(t, out.Projects[0].Private)
		assert.Equal(t, int64(1), out.Projects[0].AdminsCount)
		require.Len(t, out.Chats, 1)
		assert.Equal(t, "channel", out.Chats[0].Kind)
	})

	t.Run("ten of each by default, every project for a workspace admin", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		ws.On("IsAdmin", mock.Anything, user).Return(true, nil).Once()
		r, m := getInstance(t)
		m.ws.On("MembersCount", mock.Anything, wsID).Return(int64(1), nil).Once()
		m.ws.On("SearchMembers", mock.Anything, wsPkg.SearchMembersParams{
			Workspace: wsID, Order: wsPkg.MembersOrderName, Limit: workspaces.DefaultPrincipalsLimit,
		}).Return(nil, int64(0), nil).Once()
		m.groups.On("List", mock.Anything, groups.ListParams{Workspace: wsID, Limit: workspaces.DefaultPrincipalsLimit}).
			Return(nil, int64(0), nil).
			Once()
		m.projects.On("List", mock.Anything, projects.ListParams{
			Workspace: wsID, Caller: user, CallerIsWorkspaceAdmin: true, Limit: workspaces.DefaultPrincipalsLimit,
		}).Return(nil, int64(0), nil).Once()
		m.chats.On("SearchGrantable", mock.Anything, wsID, user, "", int32(workspaces.DefaultPrincipalsLimit)).
			Return(nil, nil).Once()

		in := workspaces.GetPrincipalsInput{WorkspaceID: wsID, Workspace: ws}
		in.Session.User = user
		resp, err := r.HandleGetPrincipals(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(workspaces.PrincipalsOutput)
		require.True(t, ok)
		assert.NotNil(t, out.Members)
		assert.NotNil(t, out.Chats)
	})
}
