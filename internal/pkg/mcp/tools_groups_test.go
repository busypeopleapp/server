package mcp_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/mcp"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
)

// testGroup is a project group of the test workspace, which the user
// manages or not.
func testGroup(t testing.TB, manage bool) projects.ProjectGroup {
	t.Helper()
	role := projects.GroupRoleMember
	if manage {
		role = projects.GroupRoleAdmin
	}
	return projects.ProjectGroup{
		ID: types.NewIDV7Random(), Workspace: testhelpers.GetTestWorkspace(t).ID(), Name: "Design", Slug: "design",
		MembersCount: 3, AdminsCount: 1, ProjectsCount: 2, MyRole: role, CanManage: manage,
	}
}

// inGroup puts a test project in a group.
func inGroup(p *projectsMocks.Project, group types.IDV7, statusesFromGroup bool) {
	p.ExpectedCalls = withoutCalls(p.ExpectedCalls, "Group", "StatusesFromGroup")
	p.On("Group").Return(&group).Maybe()
	p.On("StatusesFromGroup").Return(statusesFromGroup).Maybe()
}

func Test_ListProjects_Group(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.expectToolCall()
	g := testGroup(t, false)
	open, private := testProject(t, types.NewIDV7Random(), false), testProject(t, types.NewIDV7Random(), false)
	inGroup(open, g.ID, true)
	hidden := types.NewIDV7Random()
	inGroup(private, hidden, false)
	for _, p := range []*projectsMocks.Project{open, private} {
		p.On("Slug").Return("apollo").Maybe()
		p.On("Description").Return("").Maybe()
		p.On("OpenedTasksCount").Return(int64(0)).Maybe()
		p.On("MemberCount").Return(int64(1)).Maybe()
	}
	m.projects.On("List", mock.Anything, mock.MatchedBy(func(p projects.ListParams) bool {
		return p.Group != nil && *p.Group == g.ID && !p.WithoutGroup
	})).Return([]projects.Project{open, private}, int64(2), nil).Once()
	m.projects.On("GroupRefs", mock.Anything, []types.IDV7{g.ID, hidden}, mock.Anything).
		Return(map[types.IDV7]projects.GroupRef{
			g.ID:   {ID: g.ID, Name: "Design", Visible: true},
			hidden: {ID: hidden, Name: "Secret"},
		}, nil).Once()
	var out mcp.ListProjectsOutput
	res := call(t, h, "list_projects", map[string]any{"group": g.ID.String()}, &out)
	require.False(t, res.IsError, toolText(res))
	require.Len(t, out.Projects, 2)
	assert.Equal(t, &mcp.ProjectGroupRef{ID: g.ID.String(), Name: "Design", Visible: true}, out.Projects[0].Group)
	assert.True(t, out.Projects[0].StatusesFromGroup)
	assert.Equal(t, &mcp.ProjectGroupRef{ID: hidden.String(), Name: "Secret"}, out.Projects[1].Group,
		"a private group the user is not a member of: its name only")
}

func Test_ListProjects_NoGroup(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.expectToolCall()
	m.projects.On("List", mock.Anything, mock.MatchedBy(func(p projects.ListParams) bool {
		return p.Group == nil && p.WithoutGroup
	})).Return([]projects.Project{}, int64(0), nil).Once()
	var out mcp.ListProjectsOutput
	res := call(t, h, "list_projects", map[string]any{"group": "None"}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.Empty(t, out.Projects)
}

func Test_ListProjectGroups(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.expectToolCall()
	g := testGroup(t, true)
	m.projects.On("ListGroups", mock.Anything, mock.Anything, projects.Actor{User: userID, Workspace: projects.Admin(false)},
		int32(20), int32(0)).
		Return([]projects.ProjectGroup{g}, int64(1), nil).
		Once()
	var out mcp.ListProjectGroupsOutput
	res := call(t, h, "list_project_groups", map[string]any{}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.Equal(t, int64(1), out.Total)
	assert.Equal(t, []mcp.ProjectGroup{{
		ID: g.ID.String(), Name: "Design", Slug: "design", Members: 3, Admins: 1, Projects: 2, MyRole: "admin",
		CanManage: true,
	}}, out.Groups)
}

func Test_GetProjectGroup(t *testing.T) {
	t.Run("by slug, with its projects", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead)
		m.expectToolCall()
		g := testGroup(t, false)
		m.projects.On("GetGroupBySlug", mock.Anything, g.Workspace, "design", mock.Anything).Return(g, nil).Once()
		p := testProject(t, types.NewIDV7Random(), false)
		inGroup(p, g.ID, true)
		p.On("Slug").Return("apollo").Once()
		p.On("Description").Return("").Once()
		p.On("OpenedTasksCount").Return(int64(0)).Once()
		p.On("MemberCount").Return(int64(1)).Once()
		m.projects.On("List", mock.Anything, mock.MatchedBy(func(params projects.ListParams) bool {
			return *params.Group == g.ID && params.Archived == projects.ArchivedShow
		})).Return([]projects.Project{p}, int64(1), nil).Once()
		m.projects.On("GroupRefs", mock.Anything, []types.IDV7{g.ID}, mock.Anything).
			Return(map[types.IDV7]projects.GroupRef{g.ID: {ID: g.ID, Name: "Design", Visible: true}}, nil).Once()
		var out mcp.GetProjectGroupOutput
		res := call(t, h, "get_project_group", map[string]any{"group": "design", "archived": true}, &out)
		require.False(t, res.IsError, toolText(res))
		assert.Equal(t, "Design", out.Name)
		assert.Equal(t, int64(1), out.ProjectsTotal)
		require.Len(t, out.ProjectList, 1)
		assert.Equal(t, "Apollo", out.ProjectList[0].Name)
		assert.Equal(t, &oauth.Target{Type: "project_group", ID: g.ID.String(), Label: "Design"}, m.calls[0].Target)
	})

	t.Run("a group of another workspace is not found", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead)
		m.expectToolCall()
		g := testGroup(t, false)
		g.Workspace = types.NewIDV7Random()
		m.projects.On("GetGroup", mock.Anything, g.ID, mock.Anything).Return(g, nil).Once()
		res := call(t, h, "get_project_group", map[string]any{"group": g.ID.String()}, nil)
		assert.True(t, res.IsError)
		assert.Contains(t, toolText(res), "no such project group")
	})
}

func Test_MoveProject_DryRun(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	m.expectNicknames(false)
	p := newPlanning(t, m, false)
	p.visible(m)
	p.project.On("Slug").Return("apollo").Once()
	p.project.On("Description").Return("").Once()
	p.project.On("OpenedTasksCount").Return(int64(0)).Once()
	p.project.On("MemberCount").Return(int64(1)).Once()
	target := types.NewIDV7Random()
	m.projects.On("MoveToGroup", mock.Anything, p.projectID, projects.MoveParams{
		Group: &target, Actor: projects.Actor{User: userID, Workspace: projects.Admin(false)}, DryRun: true,
	}).Return(&projects.MovePreview{
		MembersGained: []projects.ProjectMember{
			{UserID: grantID, Email: "grace@example.com", FirstName: "Grace", LastName: "Hopper", IsAdmin: true},
		},
		SelfLosesAdmin: true,
		Categories: []labels.CategoryMove{
			{Category: labels.Category{Name: "area"}, Target: &labels.Category{Name: "area"}, Tasks: 3},
			{Category: labels.Category{Name: "kind"}, Boards: 1},
		},
		Conflicts: []labels.Conflict{{Code: "value_missing", Names: []string{"area::web"}}},
		Statuses: &projects.StatusesChange{
			Kind: projects.StatusesReplaced, Removed: []string{"Review"}, TasksReset: 4,
			BoardsReset: []projects.BoardRef{{ID: types.NewIDV7Random(), Name: "Sprint board"}},
		},
	}, nil).Once()
	var out mcp.MoveProjectOutput
	res := call(t, h, "move_project", map[string]any{
		"project": p.projectID.String(), "group": target.String(), "dry_run": true,
	}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.False(t, out.Moved)
	assert.Equal(t, "Apollo", out.Project.Name)
	require.Len(t, out.MembersGained, 1)
	assert.Equal(t, "Grace Hopper", out.MembersGained[0].Name)
	assert.True(t, out.MembersGained[0].Admin)
	assert.Empty(t, out.MembersLost)
	assert.True(t, out.SelfLosesAdmin)
	assert.Equal(t, []mcp.MovedLabel{
		{Category: "area", Action: "matched", Tasks: 3},
		{Category: "kind", Action: "copied", Boards: 1},
	}, out.Labels)
	assert.Equal(t, []mcp.MoveConflict{{Code: "value_missing", Names: []string{"area::web"}}}, out.Conflicts)
	assert.Equal(t, &mcp.MovedTaskStatuses{
		Kind: "replaced", Removed: []string{"Review"}, TasksReset: 4, BoardsReset: []string{"Sprint board"},
	}, out.Statuses)
}

func Test_MoveProject_OutOfItsGroup(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, true, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	m.expectNicknames(false)
	p := newPlanning(t, m, false)
	m.projects.On("VisibleProject", mock.Anything, mock.Anything, mock.Anything, p.projectID).
		Return(p.project, nil).Twice()
	p.project.On("Slug").Return("apollo").Once()
	p.project.On("Description").Return("").Once()
	p.project.On("OpenedTasksCount").Return(int64(0)).Once()
	p.project.On("MemberCount").Return(int64(1)).Once()
	m.projects.On("MoveToGroup", mock.Anything, p.projectID, mock.MatchedBy(func(params projects.MoveParams) bool {
		return params.Group == nil && !params.DryRun
	})).Return(&projects.MovePreview{Statuses: &projects.StatusesChange{Kind: projects.StatusesCopied}}, nil).Once()
	var out mcp.MoveProjectOutput
	res := call(t, h, "move_project", map[string]any{"project": p.projectID.String(), "group": "none"}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.True(t, out.Moved)
	assert.Equal(t, &mcp.MovedTaskStatuses{Kind: "copied"}, out.Statuses)
	assert.Equal(t, &oauth.Target{Type: "project", ID: p.projectID.String(), Label: "Apollo"}, m.calls[0].Target)
}

func Test_MoveProject_Refused(t *testing.T) {
	tests := map[string]struct {
		group string
		err   error
		want  string
	}{
		"no group given": {want: "or none to take the project out"},
		"conflicts": {
			group: types.NewIDV7Random().String(),
			err: &projects.MoveConflictsError{Conflicts: []labels.Conflict{
				{Code: "category_name_used", Names: []string{"area"}},
				{Code: "value_missing", Names: []string{"kind::bug", "kind::idea"}},
			}},
			want: "(category_name_used: area; value_missing: kind::bug, kind::idea)",
		},
		"not an admin of a group": {
			group: types.NewIDV7Random().String(), err: projects.ErrNotGroupAdmin,
			want: "only admins of the project group",
		},
		"an unknown group": {
			group: types.NewIDV7Random().String(), err: projects.ErrNoSuchGroup, want: "no such project group",
		},
		"an archived project": {
			group: types.NewIDV7Random().String(), err: projects.ErrProjectArchived, want: "archived",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			h, m := getHandler(t)
			m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
			m.expectToolCall()
			p := newPlanning(t, m, false)
			p.visible(m)
			if tt.err != nil {
				m.projects.On("MoveToGroup", mock.Anything, p.projectID, mock.Anything).Return(nil, tt.err).Once()
			}
			res := call(t, h, "move_project", map[string]any{"project": p.projectID.String(), "group": tt.group}, nil)
			assert.True(t, res.IsError)
			assert.Contains(t, toolText(res), tt.want)
		})
	}
}

func Test_ListLabels_Scopes(t *testing.T) {
	t.Run("a project's, its group's included", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead)
		m.expectToolCall()
		p := newPlanning(t, m, true)
		p.visible(m)
		group := types.NewIDV7Random()
		m.labels.ExpectedCalls = nil
		m.labels.On("Categories", mock.Anything, labels.ProjectScope(p.projectID)).Return([]labels.Category{
			{Name: "area", Scope: labels.ProjectScope(p.projectID)},
			{Name: "team", Scope: labels.GroupScope(group)},
		}, nil).Once()
		var out mcp.ListLabelsOutput
		res := call(t, h, "list_labels", map[string]any{"project": p.projectID.String()}, &out)
		require.False(t, res.IsError, toolText(res))
		require.Len(t, out.Categories, 2)
		assert.Equal(t, "project", out.Categories[0].Scope)
		assert.Equal(t, "group", out.Categories[1].Scope)
	})

	t.Run("a group's", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead)
		m.expectToolCall()
		g := testGroup(t, false)
		m.projects.On("GroupLabelsReadable", mock.Anything, g.Workspace, g.ID, mock.Anything).
			Return([]types.IDV7{}, nil).Once()
		m.projects.On("GetGroup", mock.Anything, g.ID, mock.Anything).Return(g, nil).Once()
		m.labels.On("Categories", mock.Anything, labels.GroupScope(g.ID)).Return([]labels.Category{
			{Name: "team", Scope: labels.GroupScope(g.ID), Values: []labels.Value{{Name: "core"}}},
		}, nil).Once()
		var out mcp.ListLabelsOutput
		res := call(t, h, "list_labels", map[string]any{"group": g.ID.String()}, &out)
		require.False(t, res.IsError, toolText(res))
		require.Len(t, out.Categories, 1)
		assert.Equal(t, "team::core", out.Categories[0].Values[0].Label)
		assert.Equal(t, &oauth.Target{Type: "project_group", ID: g.ID.String(), Label: "Design"}, m.calls[0].Target)
	})

	t.Run("a group whose labels the user may not read", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead)
		m.expectToolCall()
		group := types.NewIDV7Random()
		m.projects.On("GroupLabelsReadable", mock.Anything, mock.Anything, group, mock.Anything).
			Return(nil, projects.ErrNoSuchGroup).Once()
		res := call(t, h, "list_labels", map[string]any{"group": group.String()}, nil)
		assert.True(t, res.IsError)
		assert.Contains(t, toolText(res), "no such project group")
	})

	t.Run("project or group, not both", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead)
		m.expectToolCall()
		res := call(t, h, "list_labels", map[string]any{
			"project": types.NewIDV7Random().String(), "group": types.NewIDV7Random().String(),
		}, nil)
		assert.True(t, res.IsError)
		assert.Contains(t, toolText(res), "one of them")
	})
}

func Test_GroupLabels(t *testing.T) {
	t.Run("create a category with its values", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		g := testGroup(t, true)
		m.projects.On("GetGroupBySlug", mock.Anything, g.Workspace, "design", mock.Anything).Return(g, nil).Once()
		category := types.NewIDV7Random()
		m.db.ExpectBegin()
		m.projects.On("CreateGroupLabelCategory", mock.Anything, g.ID, labels.CategoryParams{Name: "team"},
			mock.Anything).Return(labels.Category{ID: category, Name: "team"}, nil).Once()
		m.projects.On("CreateGroupLabelValue", mock.Anything, g.ID, category, labels.ValueParams{Name: "core"},
			mock.Anything).Return(labels.Value{}, nil).Once()
		m.db.ExpectCommit()
		m.labels.On("Categories", mock.Anything, labels.GroupScope(g.ID)).Return([]labels.Category{
			{ID: category, Name: "team", Scope: labels.GroupScope(g.ID), Values: []labels.Value{{Name: "core"}}},
		}, nil).Once()
		var out mcp.LabelCategory
		res := call(t, h, "create_label", map[string]any{
			"group": "design", "label": "team", "values": []string{"core"},
		}, &out)
		require.False(t, res.IsError, toolText(res))
		assert.Equal(t, "group", out.Scope)
		assert.Equal(t, "team::core", out.Values[0].Label)
		assert.Equal(t, &oauth.Target{Type: "project_group", ID: g.ID.String(), Label: "Design"}, m.calls[0].Target)
	})

	t.Run("update a value", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		g := testGroup(t, true)
		m.projects.On("GetGroup", mock.Anything, g.ID, mock.Anything).Return(g, nil).Once()
		category, value := types.NewIDV7Random(), types.NewIDV7Random()
		m.labels.On("Categories", mock.Anything, labels.GroupScope(g.ID)).Return([]labels.Category{
			{
				ID:     category,
				Name:   "team",
				Scope:  labels.GroupScope(g.ID),
				Values: []labels.Value{{ID: value, Name: "core"}},
			},
		}, nil).Twice()
		m.projects.On("UpdateGroupLabelValue", mock.Anything, g.ID, value, labels.ValueUpdate{Color: new("#112233")}).
			Return(labels.Value{}, nil).Once()
		res := call(t, h, "update_label", map[string]any{
			"group": g.ID.String(), "label": "Team::CORE", "color": "#112233",
		}, nil)
		require.False(t, res.IsError, toolText(res))
	})

	t.Run("delete a category", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		g := testGroup(t, true)
		m.projects.On("GetGroup", mock.Anything, g.ID, mock.Anything).Return(g, nil).Once()
		category := types.NewIDV7Random()
		m.labels.On("Categories", mock.Anything, labels.GroupScope(g.ID)).
			Return([]labels.Category{{ID: category, Name: "team", Scope: labels.GroupScope(g.ID)}}, nil).Once()
		m.projects.On("DeleteGroupLabelCategory", mock.Anything, g.ID, category).Return(nil).Once()
		var out mcp.DeleteLabelOutput
		res := call(t, h, "delete_label", map[string]any{"group": g.ID.String(), "label": "team"}, &out)
		require.False(t, res.IsError, toolText(res))
		assert.Equal(t, mcp.DeleteLabelOutput{Deleted: true, Label: "team"}, out)
	})

	t.Run("refused to a group's plain member", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		g := testGroup(t, false)
		m.projects.On("GetGroup", mock.Anything, g.ID, mock.Anything).Return(g, nil).Once()
		res := call(t, h, "delete_label", map[string]any{"group": g.ID.String(), "label": "team"}, nil)
		assert.True(t, res.IsError)
		assert.Contains(t, toolText(res), "only admins of the project group")
	})

	t.Run("a group's category through a project names the group", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		p := newPlanning(t, m, true)
		p.visible(m)
		p.projectAdmin(true)
		group := types.NewIDV7Random()
		m.projects.On("DeleteLabelCategory", mock.Anything, p.projectID, p.priority, new(userID)).
			Return(&projects.InheritedError{
				Err:   labels.ErrCategoryManagedByGroup,
				Group: projects.GroupRef{ID: group, Name: "Design"},
			}).Once()
		res := call(t, h, "delete_label", map[string]any{"project": p.projectID.String(), "label": "priority"}, nil)
		assert.True(t, res.IsError)
		assert.Contains(t, toolText(res), `belongs to the project group "Design" (`+group.String()+`)`)
	})
}

// withoutCalls drops the expectations of methods, for a test to set its
// own.
func withoutCalls(calls []*mock.Call, methods ...string) []*mock.Call {
	out := make([]*mock.Call, 0, len(calls))
	for _, c := range calls {
		if !slices.Contains(methods, c.Method) {
			out = append(out, c)
		}
	}
	return out
}
