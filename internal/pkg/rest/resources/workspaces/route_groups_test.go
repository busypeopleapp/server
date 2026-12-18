package workspaces_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/groups"
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_Groups(t *testing.T) {
	wsID, gid, actor := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("lists groups", func(t *testing.T) {
		r, m := getInstance(t)
		m.groups.On("List", mock.Anything, groups.ListParams{Workspace: wsID, Text: new("des")}).
			Return([]groups.Group{{ID: gid, Name: "Design", MembersCount: 3}}, int64(1), nil).Once()

		in := workspaces.GetGroupsInput{Text: "des", WorkspaceID: wsID}
		resp, err := r.HandleGetGroups(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(workspaces.GroupsOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		assert.Equal(t, uint64(3), out.List[0].MembersCount)
	})

	t.Run("a used name is a conflict on the name", func(t *testing.T) {
		r, m := getInstance(t)
		m.groups.On("Create", mock.Anything, mock.MatchedBy(func(p groups.CreateParams) bool {
			return p.Workspace == wsID && p.Name == "Design" && *p.Actor == actor
		})).Return(groups.Group{}, groups.ErrUsedName).Once()

		in := workspaces.PostGroupInput{Name: "Design", WorkspaceID: wsID}
		in.Session.User = actor
		_, err := r.HandlePostGroup(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Conflict, restErr.Type)
		assert.Contains(t, restErr.Fields, "name")
	})

	t.Run("members come with their member details, in group order", func(t *testing.T) {
		r, m := getInstance(t)
		alice, bob := types.NewIDV7Random(), types.NewIDV7Random()
		added := time.Now()
		m.groups.On("Members", mock.Anything, wsID, gid, int32(0), int32(0)).
			Return([]groups.Member{{User: bob, AddedOn: added}, {User: alice, AddedOn: added}}, int64(2), nil).Once()
		m.ws.On("GetMembers", mock.Anything, wsID, []types.IDV7{bob, alice}).Return([]wsPkg.WorkspaceMember{
			{UserID: alice, FirstName: "Alice", HasPassword: true, Active: true},
			{UserID: bob, FirstName: "Bob", HasPassword: true, Active: true},
		}, nil).Once()

		in := workspaces.GroupMembersInput{GroupID: gid, WorkspaceID: wsID}
		resp, err := r.HandleGetGroupMembers(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(workspaces.GroupMembersOutput)
		require.True(t, ok)
		require.Len(t, out.List, 2)
		assert.Equal(t, "Bob", out.List[0].FirstName)
		assert.Equal(t, added, out.List[0].AddedOn)
	})

	t.Run("an unknown group is a 404", func(t *testing.T) {
		r, m := getInstance(t)
		m.groups.On("Delete", mock.Anything, wsID, gid, &actor).Return(groups.ErrNoSuchGroup).Once()

		in := workspaces.AdminGroupInput{GroupID: gid, WorkspaceID: wsID}
		in.Session.User = actor
		_, err := r.HandleDeleteGroup(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("adding non-members is refused", func(t *testing.T) {
		r, m := getInstance(t)
		user := types.NewIDV7Random()
		m.groups.On("AddMembers", mock.Anything, wsID, gid, []types.IDV7{user}, &actor).
			Return(groups.ErrInvalidMembers).Once()

		in := workspaces.PostGroupMembersInput{GroupID: gid, Users: []types.IDV7{user}, WorkspaceID: wsID}
		in.Session.User = actor
		_, err := r.HandlePostGroupMembers(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})
}
