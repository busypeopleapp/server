package projects_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/authctx"
	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/projects"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
)

// inGroup puts a project mock in `group`.
func inGroup(p *projectsMocks.Project, group types.IDV7) *projectsMocks.Project {
	p.ExpectedCalls = slices.DeleteFunc(p.ExpectedCalls, func(c *mock.Call) bool { return c.Method == "Group" })
	p.On("Group").Return(&group).Maybe()
	return p
}

// expectGroupRefs replaces the default (no group) answer of GroupRefs.
func expectGroupRefs(m *mocks, refs ...projectsPkg.GroupRef) {
	m.projects.ExpectedCalls = slices.DeleteFunc(m.projects.ExpectedCalls, func(c *mock.Call) bool {
		return c.Method == "GroupRefs"
	})
	byID := map[types.IDV7]projectsPkg.GroupRef{}
	for _, ref := range refs {
		byID[ref.ID] = ref
	}
	m.projects.On("GroupRefs", mock.Anything, mock.Anything, mock.Anything).Return(byID, nil)
}

func Test_Resource_ProjectGroups(t *testing.T) {
	wsID, user, group := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a project names its group, its slug and icon when visible", func(t *testing.T) {
		r, m := getInstance(t)
		visible := inGroup(newProjectMock(t, types.NewIDV7Random(), wsID), group)
		hiddenGroup := types.NewIDV7Random()
		hidden := inGroup(newProjectMock(t, types.NewIDV7Random(), wsID), hiddenGroup)
		none := newProjectMock(t, types.NewIDV7Random(), wsID)
		expectGroupRefs(m,
			projectsPkg.GroupRef{ID: group, Name: "Design", Slug: "design", Visible: true},
			projectsPkg.GroupRef{ID: hiddenGroup, Name: "Secret"},
		)
		m.projects.On("List", mock.Anything, mock.Anything, mock.Anything).
			Return([]projectsPkg.Project{visible, hidden, none}, int64(3), nil).Once()

		resp, err := r.HandleGet(t.Context(), projects.GetInput{WorkspaceID: wsID})
		require.NoError(t, err)
		out, ok := resp.Response.(projects.ProjectsOutput)
		require.True(t, ok)
		require.Len(t, out.List, 3)
		require.NotNil(t, out.List[0].ProjectGroup)
		assert.Equal(t, projects.ProjectGroupRefOutput{
			ID: group, Name: "Design", Slug: new("design"), LucideIcon: new(""), Visible: true,
		}, *out.List[0].ProjectGroup)
		require.NotNil(t, out.List[1].ProjectGroup)
		assert.Equal(t, projects.ProjectGroupRefOutput{ID: hiddenGroup, Name: "Secret"}, *out.List[1].ProjectGroup)
		assert.Nil(t, out.List[2].ProjectGroup)
		// Only a project's own route tells whether it may leave its group.
		assert.Nil(t, out.List[0].CanRemoveFromGroup)
	})

	t.Run("the group filter of the list", func(t *testing.T) {
		r, m := getInstance(t)
		m.projects.On("List", mock.Anything, mock.MatchedBy(func(p projectsPkg.ListParams) bool {
			return p.WithoutGroup && p.Group == nil
		}), mock.Anything).Return([]projectsPkg.Project{}, int64(0), nil).Once()
		m.projects.On("List", mock.Anything, mock.MatchedBy(func(p projectsPkg.ListParams) bool {
			return !p.WithoutGroup && p.Group != nil && *p.Group == group
		}), mock.Anything).Return([]projectsPkg.Project{}, int64(0), nil).Once()

		_, err := r.HandleGet(t.Context(), projects.GetInput{WorkspaceID: wsID, Group: "none"})
		require.NoError(t, err)
		_, err = r.HandleGet(t.Context(), projects.GetInput{WorkspaceID: wsID, Group: group.String()})
		require.NoError(t, err)
	})

	t.Run("a group filter neither an identifier nor none is refused", func(t *testing.T) {
		r, _ := getInstance(t)
		_, err := r.HandleGet(t.Context(), projects.GetInput{WorkspaceID: wsID, Group: "design"})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		assert.Contains(t, restErr.Fields, "group")
		_, err = r.HandleGetMy(t.Context(), projects.GetMyInput{
			WorkspaceID: wsID, User: testhelpers.GetTestUser(t, user), Group: "design",
		})
		require.ErrorAs(t, err, &restErr)
		assert.Contains(t, restErr.Fields, "group")
	})

	t.Run("the group filter of my projects", func(t *testing.T) {
		grouped := inGroup(newProjectMock(t, types.NewIDV7Random(), wsID), group)
		other := inGroup(newProjectMock(t, types.NewIDV7Random(), wsID), types.NewIDV7Random())
		ungrouped := newProjectMock(t, types.NewIDV7Random(), wsID)
		for filter, want := range map[string]types.IDV7{group.String(): grouped.ID(), "none": ungrouped.ID()} {
			r, m := getInstance(t)
			m.projects.On("MyProjects", mock.Anything, user, wsID).
				Return([]projectsPkg.MyProject{{Project: grouped}, {Project: other}, {Project: ungrouped}}, nil).Once()

			resp, err := r.HandleGetMy(t.Context(), projects.GetMyInput{
				WorkspaceID: wsID, User: testhelpers.GetTestUser(t, user), Group: filter,
			})
			require.NoError(t, err)
			out, ok := resp.Response.(projects.MyProjectsOutput)
			require.True(t, ok)
			require.Len(t, out.List, 1, filter)
			assert.Equal(t, want, out.List[0].ID, filter)
		}
	})

	t.Run("a project tells whether the caller may take it out of its group", func(t *testing.T) {
		for _, canManage := range []bool{true, false} {
			r, m := getInstance(t)
			pid := types.NewIDV7Random()
			m.projects.On("Get", mock.Anything, pid).Return(inGroup(newProjectMock(t, pid, wsID), group), nil).Once()
			expectGroupRefs(m, projectsPkg.GroupRef{ID: group, Name: "Design", Visible: true})
			m.projects.On("CanManageGroup", mock.Anything, group, mock.MatchedBy(func(a projectsPkg.Actor) bool {
				return a.User == user
			})).Return(canManage, nil).Once()

			ctx := authctx.WithUser(t.Context(), testhelpers.GetTestUser(t, user))
			m.projects.On("CanSwitchStatuses", mock.Anything, mock.Anything, mock.Anything).
				Return(canManage, nil).
				Once()
			resp, err := r.HandleGetByID(ctx, projects.GetByIDInput{ID: pid, WorkspaceID: wsID})
			require.NoError(t, err)
			out, ok := resp.Response.(projects.ProjectOutput)
			require.True(t, ok)
			require.NotNil(t, out.CanRemoveFromGroup)
			assert.Equal(t, canManage, *out.CanRemoveFromGroup)
			require.NotNil(t, out.CanSwitchStatuses)
			assert.Equal(t, canManage, *out.CanSwitchStatuses)
		}
	})

	t.Run("members tell where their rights come from, and the source filter is forwarded", func(t *testing.T) {
		r, m := getInstance(t)
		pid := types.NewIDV7Random()
		m.projects.On("Get", mock.Anything, pid).Return(inGroup(newProjectMock(t, pid, wsID), group), nil).Once()
		// Named whatever the caller sees of the group.
		expectGroupRefs(m, projectsPkg.GroupRef{ID: group, Name: "Design"})
		both := projectsPkg.ProjectMember{
			UserID: types.NewIDV7Random(), IsAdmin: true,
			Direct: true, GroupMember: true, GroupAdmin: true,
		}
		own := projectsPkg.ProjectMember{
			UserID: types.NewIDV7Random(),
			Direct: true,
		}
		m.projects.On("SearchMembers", mock.Anything, mock.MatchedBy(func(p projectsPkg.SearchMembersParams) bool {
			return p.Source == projectsPkg.MemberSourceGroup
		}), mock.Anything).Return([]projectsPkg.ProjectMember{both, own}, int64(2), nil).Once()

		resp, err := r.HandleGetMembers(t.Context(), projects.GetMembersInput{
			ID: pid, WorkspaceID: wsID, Source: "group",
		})
		require.NoError(t, err)
		out, ok := resp.Response.(projects.ProjectMembersOutput)
		require.True(t, ok)
		require.Len(t, out.List, 2)
		designGroup := &projects.ProjectGroupNameOutput{ID: group, Name: "Design"}
		assert.Equal(t, projects.MembershipViaOutput{Project: true, Group: designGroup}, out.List[0].MemberVia)
		assert.Equal(t, projects.MembershipViaOutput{Group: designGroup}, out.List[0].AdminVia)
		assert.Equal(t, projects.MembershipViaOutput{Project: true}, out.List[1].MemberVia)
		assert.Equal(t, projects.MembershipViaOutput{}, out.List[1].AdminVia)
	})

	t.Run("a right the group gives is refused with the group", func(t *testing.T) {
		for kind, domainErr := range map[resterrors.ErrorType]error{
			resterrors.ProjectMemberInherited: projectsPkg.ErrProjectMemberInherited,
			resterrors.ProjectAdminInherited:  projectsPkg.ErrProjectAdminInherited,
		} {
			r, m := getInstance(t)
			pid, caller, target := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
			in := projectAndAdminInput(t, m, wsID, pid, caller, target)
			inherited := &projectsPkg.InheritedError{
				Err: domainErr, Group: projectsPkg.GroupRef{ID: group, Name: "Design"},
			}
			var err error
			if kind == resterrors.ProjectMemberInherited {
				m.projects.On("RemoveMember", mock.Anything, pid, target, mock.Anything).Return(inherited).Once()
				_, err = r.HandleDeleteMember(t.Context(), in)
			} else {
				m.projects.On("UnsetAdmin", mock.Anything, pid, target, mock.Anything).Return(inherited).Once()
				_, err = r.HandleDeleteAdmin(t.Context(), in)
			}
			var restErr *resterrors.Error
			require.ErrorAs(t, err, &restErr)
			assert.Equal(t, kind, restErr.Type)
			require.NotNil(t, restErr.Data.Group)
			assert.Equal(t, resterrors.ErrorGroupData{ID: group.String(), Name: "Design"}, *restErr.Data.Group)
		}
	})
}
