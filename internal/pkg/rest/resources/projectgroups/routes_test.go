package projectgroups_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/projectgroups"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// requireRESTError checks `err` is a REST error of type `want`.
func requireRESTError(t *testing.T, err error, want resterrors.ErrorType) {
	t.Helper()
	var restErr *resterrors.Error
	require.ErrorAs(t, err, &restErr)
	assert.Equal(t, want, restErr.Type)
}

func Test_Resource_HandleGet(t *testing.T) {
	r, m := getInstance(t)
	ws, uid := types.NewIDV7Random(), types.NewIDV7Random()
	m.On("ListGroups", mock.Anything, ws, mock.MatchedBy(func(a projectsPkg.Actor) bool { return a.User == uid }),
		mock.Anything, int32(0)).
		Return([]projectsPkg.ProjectGroup{group(types.NewIDV7Random(), ws, projectsPkg.GroupRoleMember)}, int64(1), nil).
		Once()

	resp, err := r.HandleGet(t.Context(), projectgroups.GetInput{
		WorkspaceID: ws, User: testhelpers.GetTestUser(t, uid),
	})
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	out, ok := resp.Response.(projectgroups.GroupsOutput)
	require.True(t, ok)
	require.Len(t, out.List, 1)
	assert.Equal(t, "member", out.List[0].MyRole)
	assert.False(t, out.List[0].CanManage)
	assert.False(t, out.List[0].CanCreateProject)
	assert.Equal(t, uint64(3), out.List[0].MembersCount)
}

func Test_Resource_HandlePost(t *testing.T) {
	ws, uid, gid := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("creates the group with its creator as admin", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("CreateGroup", mock.Anything, projectsPkg.CreateGroupParams{
			Workspace: ws, Name: "Design", Private: true, Creator: uid,
		}).Return(group(gid, ws, projectsPkg.GroupRoleAdmin), nil).Once()

		resp, err := r.HandlePost(t.Context(), projectgroups.PostInput{
			WorkspaceID: ws, User: testhelpers.GetTestUser(t, uid), Name: "Design", Private: true,
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		out, ok := resp.Response.(projectgroups.ProjectGroupOutput)
		require.True(t, ok)
		assert.Equal(t, gid, out.ID)
		assert.Equal(t, "admin", out.MyRole)
		assert.True(t, out.CanManage)
		assert.True(t, out.CanCreateProject)
	})

	t.Run("a used name is a conflict", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("CreateGroup", mock.Anything, mock.Anything).
			Return(projectsPkg.ProjectGroup{}, projectsPkg.ErrUsedGroupName).Once()
		_, err := r.HandlePost(t.Context(), projectgroups.PostInput{
			WorkspaceID: ws, User: testhelpers.GetTestUser(t, uid), Name: "Design",
		})
		requireRESTError(t, err, resterrors.Conflict)
	})
}

func Test_Resource_HandleGetByID(t *testing.T) {
	ws, uid, gid, pid := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("the group with the projects the caller sees", func(t *testing.T) {
		r, m := getInstance(t)
		expectGetGroup(m, uid, group(gid, ws, projectsPkg.GroupRoleNone))
		m.On("List", mock.Anything, mock.MatchedBy(func(p projectsPkg.ListParams) bool {
			return p.Workspace == ws && p.Group != nil && *p.Group == gid && p.Caller == uid &&
				p.Archived == projectsPkg.ArchivedShow && p.Offset == 0
		})).Return([]projectsPkg.Project{newProject(t, pid, ws, gid)}, int64(1), nil).Once()

		resp, err := r.HandleGetByID(t.Context(), projectgroups.GetByIDInput{
			WorkspaceID: ws, User: testhelpers.GetTestUser(t, uid), ID: gid, Archived: "show",
		})
		require.NoError(t, err)
		out, ok := resp.Response.(projectgroups.ProjectGroupWithProjectsOutput)
		require.True(t, ok)
		assert.Equal(t, gid, out.ID)
		require.Len(t, out.Projects, 1)
		assert.Equal(t, pid, out.Projects[0].ID)
		require.NotNil(t, out.Projects[0].ProjectGroup)
		assert.Equal(t, gid, out.Projects[0].ProjectGroup.ID)
		assert.True(t, out.Projects[0].ProjectGroup.Visible)
	})

	t.Run("a group of another workspace is missing", func(t *testing.T) {
		r, m := getInstance(t)
		expectGetGroup(m, uid, group(gid, types.NewIDV7Random(), projectsPkg.GroupRoleAdmin))
		_, err := r.HandleGetByID(t.Context(), projectgroups.GetByIDInput{
			WorkspaceID: ws, User: testhelpers.GetTestUser(t, uid), ID: gid,
		})
		requireRESTError(t, err, resterrors.NotFound)
	})

	t.Run("a hidden group is missing", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("GetGroup", mock.Anything, gid, mock.Anything).
			Return(projectsPkg.ProjectGroup{}, projectsPkg.ErrNoSuchGroup).Once()
		_, err := r.HandleGetByID(t.Context(), projectgroups.GetByIDInput{
			WorkspaceID: ws, User: testhelpers.GetTestUser(t, uid), ID: gid,
		})
		requireRESTError(t, err, resterrors.NotFound)
	})
}

func Test_Resource_HandleGetBySlug(t *testing.T) {
	r, m := getInstance(t)
	ws, uid, gid := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	m.On("GetGroupBySlug", mock.Anything, ws, "design", mock.Anything).
		Return(group(gid, ws, projectsPkg.GroupRoleMember), nil).Once()
	m.On("List", mock.Anything, mock.Anything).Return([]projectsPkg.Project{}, int64(0), nil).Once()

	resp, err := r.HandleGetBySlug(t.Context(), projectgroups.GetBySlugInput{
		WorkspaceID: ws, User: testhelpers.GetTestUser(t, uid), Slug: "design",
	})
	require.NoError(t, err)
	out, ok := resp.Response.(projectgroups.ProjectGroupWithProjectsOutput)
	require.True(t, ok)
	assert.Equal(t, gid, out.ID)
	assert.Empty(t, out.Projects)
	assert.NotNil(t, out.Projects)
}

func Test_Resource_HandlePatchID(t *testing.T) {
	ws, uid, gid := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a member who does not manage the group is refused", func(t *testing.T) {
		r, m := getInstance(t)
		expectGetGroup(m, uid, group(gid, ws, projectsPkg.GroupRoleMember))
		_, err := r.HandlePatchID(t.Context(), projectgroups.PatchIDInput{
			WorkspaceID: ws, User: testhelpers.GetTestUser(t, uid), ID: gid, Name: new("Ops"),
		})
		requireRESTError(t, err, resterrors.Forbidden)
	})

	t.Run("a group admin changes it", func(t *testing.T) {
		r, m := getInstance(t)
		g := group(gid, ws, projectsPkg.GroupRoleAdmin)
		expectGetGroup(m, uid, g)
		m.On("UpdateGroup", mock.Anything, gid, mock.MatchedBy(func(p projectsPkg.UpdateGroupParams) bool {
			return p.Name != nil && *p.Name == "Ops" && p.Slug == nil && p.Actor != nil && *p.Actor == uid
		})).Return(nil).Once()
		g.Name = "Ops"
		expectGetGroup(m, uid, g)

		resp, err := r.HandlePatchID(t.Context(), projectgroups.PatchIDInput{
			WorkspaceID: ws, User: testhelpers.GetTestUser(t, uid), ID: gid, Name: new("Ops"),
		})
		require.NoError(t, err)
		out, ok := resp.Response.(projectgroups.ProjectGroupOutput)
		require.True(t, ok)
		assert.Equal(t, "Ops", out.Name)
	})

	t.Run("a used slug is a conflict", func(t *testing.T) {
		r, m := getInstance(t)
		expectGetGroup(m, uid, group(gid, ws, projectsPkg.GroupRoleAdmin))
		m.On("UpdateGroup", mock.Anything, gid, mock.Anything).Return(projectsPkg.ErrUsedGroupSlug).Once()
		_, err := r.HandlePatchID(t.Context(), projectgroups.PatchIDInput{
			WorkspaceID: ws, User: testhelpers.GetTestUser(t, uid), ID: gid, Slug: new("ops"),
		})
		requireRESTError(t, err, resterrors.Conflict)
	})
}

func Test_Resource_HandleDeleteID(t *testing.T) {
	r, m := getInstance(t)
	ws, uid, gid := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	expectGetGroup(m, uid, group(gid, ws, projectsPkg.GroupRoleAdmin))
	m.On("DeleteGroup", mock.Anything, gid, mock.MatchedBy(func(a *types.IDV7) bool { return *a == uid })).
		Return(nil).Once()

	_, err := r.HandleDeleteID(t.Context(), projectgroups.IDInput{
		WorkspaceID: ws, User: testhelpers.GetTestUser(t, uid), ID: gid,
	})
	require.NoError(t, err)
}

func Test_Resource_HandleGetMembers(t *testing.T) {
	r, m := getInstance(t)
	ws, uid, gid := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	expectGetGroup(m, uid, group(gid, ws, projectsPkg.GroupRoleNone))
	m.On("SearchGroupMembers", mock.Anything, mock.MatchedBy(func(p projectsPkg.SearchGroupMembersParams) bool {
		return p.Group == gid && p.Workspace == ws && p.AdminOnly && p.Text != nil && *p.Text == "alice"
	})).Return([]projectsPkg.ProjectMember{{UserID: uid, Email: "alice@example.com", IsAdmin: true}}, int64(1), nil).
		Once()

	resp, err := r.HandleGetMembers(t.Context(), projectgroups.GetMembersInput{
		WorkspaceID: ws, User: testhelpers.GetTestUser(t, uid), ID: gid, Admin: true, Text: "alice",
	})
	require.NoError(t, err)
	out, ok := resp.Response.(projectgroups.GroupMembersOutput)
	require.True(t, ok)
	require.Len(t, out.List, 1)
	assert.True(t, out.List[0].IsAdmin)
}

func Test_Resource_MemberRoutes(t *testing.T) {
	ws, uid, gid, target := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	in := func(t *testing.T) projectgroups.MemberInput {
		return projectgroups.MemberInput{
			WorkspaceID: ws, User: testhelpers.GetTestUser(t, uid), ID: gid, UserID: target,
		}
	}

	t.Run("a group admin adds a member", func(t *testing.T) {
		r, m := getInstance(t)
		expectGetGroup(m, uid, group(gid, ws, projectsPkg.GroupRoleAdmin))
		m.On("AddGroupMember", mock.Anything, gid, target, false).Return(nil).Once()
		_, err := r.HandlePutMember(t.Context(), in(t))
		require.NoError(t, err)
	})

	t.Run("a user outside the workspace is refused", func(t *testing.T) {
		r, m := getInstance(t)
		expectGetGroup(m, uid, group(gid, ws, projectsPkg.GroupRoleAdmin))
		m.On("SetGroupAdmin", mock.Anything, gid, target).Return(projectsPkg.ErrInvalidUser).Once()
		_, err := r.HandlePutAdmin(t.Context(), in(t))
		requireRESTError(t, err, resterrors.InvalidRequest)
	})

	t.Run("a member who does not manage the group is refused", func(t *testing.T) {
		r, m := getInstance(t)
		expectGetGroup(m, uid, group(gid, ws, projectsPkg.GroupRoleMember))
		_, err := r.HandleDeleteMember(t.Context(), in(t))
		requireRESTError(t, err, resterrors.Forbidden)
	})

	t.Run("a group admin removes a member and revokes an admin", func(t *testing.T) {
		r, m := getInstance(t)
		expectGetGroup(m, uid, group(gid, ws, projectsPkg.GroupRoleAdmin))
		m.On("RemoveGroupMember", mock.Anything, gid, target).Return(nil).Once()
		_, err := r.HandleDeleteMember(t.Context(), in(t))
		require.NoError(t, err)

		expectGetGroup(m, uid, group(gid, ws, projectsPkg.GroupRoleAdmin))
		m.On("UnsetGroupAdmin", mock.Anything, gid, target).Return(nil).Once()
		_, err = r.HandleDeleteAdmin(t.Context(), in(t))
		require.NoError(t, err)
	})

	t.Run("a failure is a server error", func(t *testing.T) {
		r, m := getInstance(t)
		expectGetGroup(m, uid, group(gid, ws, projectsPkg.GroupRoleAdmin))
		m.On("AddGroupMember", mock.Anything, gid, target, false).Return(errors.New("boom")).Once()
		_, err := r.HandlePutMember(t.Context(), in(t))
		requireRESTError(t, err, resterrors.Server)
	})
}
