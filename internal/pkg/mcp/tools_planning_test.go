package mcp_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/mcp"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
)

// planning is a project with statuses, labels, milestones and sprints.
type planning struct {
	project                    *projectsMocks.Project
	projectID                  types.IDV7
	doing, priority, high, low types.IDV7
	area, backend              types.IDV7
	v1, v1Description          types.IDV7
}

// newPlanning is a project the test user is a member of, with milestones
// and sprints (the current one is 4) when enabled.
func newPlanning(t testing.TB, m *mocks, enabled bool) *planning {
	t.Helper()
	p := &planning{
		projectID: types.NewIDV7Random(), doing: types.NewIDV7Random(),
		priority: types.NewIDV7Random(), high: types.NewIDV7Random(), low: types.NewIDV7Random(),
		area: types.NewIDV7Random(), backend: types.NewIDV7Random(), v1: types.NewIDV7Random(),
		v1Description: types.NewIDV7Random(),
	}
	p.project = testProject(t, p.projectID, false, userID)
	p.project.On("MilestonesEnabled").Return(enabled).Maybe()
	p.project.On("Sprints").Return(projects.SprintSettings{Enabled: enabled, Current: 4}).Maybe()
	m.projects.On("ListTaskStatuses", mock.Anything, p.projectID).
		Return([]projects.TaskStatus{{ID: p.doing, Name: "Doing"}}, nil).Maybe()
	m.labels.On("Categories", mock.Anything, labels.ProjectScope(p.projectID)).Return([]labels.Category{
		{
			ID:     p.priority,
			Name:   "priority",
			Values: []labels.Value{{ID: p.high, Name: "high"}, {ID: p.low, Name: "low"}},
		},
		{ID: p.area, Name: "area", Multiple: true, Values: []labels.Value{{ID: p.backend, Name: "backend"}}},
	}, nil).Maybe()
	m.projects.On("ListMilestones", mock.Anything, p.projectID).
		Return([]projects.Milestone{{
			ID: p.v1, Name: "V1", DescriptionDocument: types.NewNullIDV7FromIDV7(&p.v1Description), TasksCount: 2,
		}}, nil).Maybe()
	return p
}

// visible lets the project be found.
func (p *planning) visible(m *mocks) {
	m.projects.On("VisibleProject", mock.Anything, mock.Anything, mock.Anything, p.projectID).
		Return(p.project, nil).Once()
}

func Test_CreateTask_Planning(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	m.expectNicknames(false)
	p := newPlanning(t, m, true)
	p.visible(m)
	parentID := types.NewIDV7Random()
	m.projects.On("GetTaskByNumber", mock.Anything, mock.Anything, int64(7)).
		Return(projects.Task{ID: parentID}, nil).Once()
	m.db.ExpectBegin()
	taskID := types.NewIDV7Random()
	created := projects.Task{
		ID:         taskID,
		Number:     8,
		Project:    p.projectID,
		Name:       "Thrusters",
		ParentTask: types.NewNullIDV7FromIDV7(&parentID),
		Status:     types.NewNullIDV7FromIDV7(&p.doing),
		Milestone:  types.NewNullIDV7FromIDV7(&p.v1),
		Sprint:     new(int32(4)),
		Labels:     []labels.Label{{Category: p.priority, Value: p.high}, {Category: p.area, Value: p.backend}},
	}
	m.projects.On("CreateTask", mock.Anything, mock.MatchedBy(func(c projects.CreateTaskParams) bool {
		return c.Name == "Thrusters" && c.ParentTask != nil && *c.ParentTask == parentID &&
			c.Status != nil && *c.Status == p.doing && c.Milestone != nil && *c.Milestone == p.v1 &&
			c.Sprint != nil && *c.Sprint == 4 && slices.Equal(c.Labels, []types.IDV7{p.high, p.backend})
	}), mock.Anything).Return(created, nil).Once()
	var order []string
	m.projects.On("CreateTask", mock.Anything, mock.MatchedBy(func(c projects.CreateTaskParams) bool {
		return c.ParentTask != nil && *c.ParentTask == taskID && c.Last
	}), mock.Anything).Run(func(args mock.Arguments) {
		order = append(order, args.Get(1).(projects.CreateTaskParams).Name)
	}).Return(projects.Task{}, nil).Twice()
	m.db.ExpectCommit()
	m.projects.On("VisibleTask", mock.Anything, mock.Anything, mock.Anything, parentID).
		Return(p.project, projects.Task{ID: parentID, Number: 7, Name: "Rocket"}, nil).Once()
	m.projects.On("ListTasks", mock.Anything, mock.MatchedBy(func(l projects.ListTasksParams) bool {
		return l.ParentTask != nil && *l.ParentTask == taskID && l.Order == projects.OrderTasksPosition
	})).Return([]projects.Task{{ID: types.NewIDV7Random(), Number: 9, Name: "Nozzle"}}, int64(1), nil).Once()
	var out mcp.Task
	res := call(t, h, "create_task", map[string]any{
		"project": p.projectID.String(), "name": "Thrusters", "parent": "#7", "status": "doing",
		"labels": []string{"priority::high", "area::backend"}, "milestone": "v1", "sprint": "current",
		"sub_tasks": []string{"Nozzle", " ", "Fuel"},
	}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.Equal(t, []string{"Nozzle", "Fuel"}, order, "created in the order given, each after the previous")
	assert.Equal(t, "Doing", out.Status.Name)
	assert.Equal(t, []string{"priority::high", "area::backend"}, out.Labels)
	assert.Equal(t, &mcp.Ref{ID: p.v1.String(), Name: "V1"}, out.Milestone)
	require.NotNil(t, out.ParentTask)
	assert.Equal(t, "#7", out.ParentTask.Number)
	require.Len(t, out.Children, 1)
	assert.Equal(t, "Nozzle", out.Children[0].Name)
}

func Test_CreateTask_UnknownLabel(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	p := newPlanning(t, m, true)
	p.visible(m)
	res := call(t, h, "create_task", map[string]any{
		"project": p.projectID.String(), "name": "X", "labels": []string{"priority::urgent"},
	}, nil)
	assert.True(t, res.IsError)
	assert.Contains(t, toolText(res), "priority::urgent")
	assert.Contains(t, toolText(res), "list_labels")
}

func Test_CreateTask_MilestonesDisabled(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	p := newPlanning(t, m, false)
	p.visible(m)
	res := call(t, h, "create_task", map[string]any{
		"project": p.projectID.String(), "name": "X", "milestone": "V1",
	}, nil)
	assert.True(t, res.IsError)
	assert.Contains(t, toolText(res), "milestones are disabled")
}

func Test_UpdateTask_Planning(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	m.expectNicknames(false)
	p := newPlanning(t, m, true)
	taskID := types.NewIDV7Random()
	task := projects.Task{
		ID: taskID, Number: 3, Project: p.projectID, Name: "Ship it", Milestone: types.NewNullIDV7FromIDV7(&p.v1),
		Labels: []labels.Label{{Category: p.priority, Value: p.low}},
	}
	m.projects.On("VisibleTask", mock.Anything, mock.Anything, mock.Anything, taskID).
		Return(p.project, task, nil).Once()
	m.db.ExpectBegin()
	updated := task
	updated.Milestone, updated.Sprint = types.NullIDV7{}, new(int32(5))
	m.projects.On("UpdateTask", mock.Anything, taskID, mock.MatchedBy(func(u projects.UpdateTaskParams) bool {
		return u.Status.Set && u.Status.Value == nil && u.Milestone.Set && u.Milestone.Value == nil &&
			u.Sprint.Set && *u.Sprint.Value == 5 && u.Labels != nil &&
			slices.Equal(*u.Labels, []types.IDV7{p.backend, p.high})
	}), mock.Anything).Return(updated, nil).Once()
	archived := updated
	archived.ArchivedAt = new(time.Now())
	m.projects.On("SetTaskArchived", mock.Anything, taskID, true, new(userID), mock.Anything).
		Return(archived, nil).
		Once()
	m.db.ExpectCommit()
	var out mcp.Task
	res := call(t, h, "update_task", map[string]any{
		"task": taskID.String(), "status": "todo", "milestone": "", "sprint": "next",
		"add_labels": []string{"area::backend", "priority::high"}, "remove_labels": []string{"priority::low"},
		"archived": true,
	}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.NotNil(t, out.ArchivedAt)
	assert.Nil(t, out.Milestone)
	assert.Equal(t, new(int32(5)), out.Sprint)
}

func Test_ListTasks_Filters(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.expectToolCall()
	m.expectNicknames(false)
	p := newPlanning(t, m, true)
	p.visible(m)
	filter := &labels.Filter{}
	m.labels.On("Filter", mock.Anything, labels.ProjectScope(p.projectID), "priority::high and not area::*").
		Return(filter, nil).Once()
	m.projects.On("ListTasks", mock.Anything, mock.MatchedBy(func(l projects.ListTasksParams) bool {
		return l.Labels == filter && l.WithMilestone != nil && !*l.WithMilestone &&
			slices.Equal(l.Milestone, []types.IDV7{p.v1}) && slices.Equal(l.Sprint, []int32{4, 2}) &&
			slices.Equal(l.Status, []types.IDV7{p.doing}) && l.Assigned != nil && !*l.Assigned &&
			l.Order == projects.OrderTasksDueDate && l.OrderDesc && l.TopLevelOnly && l.DueAfter != nil
	})).Return([]projects.Task{}, int64(0), nil).Once()
	res := call(t, h, "list_tasks", map[string]any{
		"project": p.projectID.String(), "labels": "priority::high and not area::*",
		"milestones": []string{"none", "V1"}, "sprints": []string{"current", "2"}, "statuses": []string{"Doing"},
		"unassigned": true, "order": "due_date", "desc": true, "top_level_only": true, "due_after": "2026-01-01",
	}, nil)
	require.False(t, res.IsError, toolText(res))
}

func Test_ListTasks_BadOrder(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.expectToolCall()
	p := newPlanning(t, m, true)
	p.visible(m)
	res := call(t, h, "list_tasks", map[string]any{"project": p.projectID.String(), "order": "random"}, nil)
	assert.True(t, res.IsError)
	assert.Contains(t, toolText(res), "order is one of")
}

func Test_ListLabels(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.expectToolCall()
	p := newPlanning(t, m, true)
	p.visible(m)
	var out mcp.ListLabelsOutput
	res := call(t, h, "list_labels", map[string]any{"project": p.projectID.String()}, &out)
	require.False(t, res.IsError, toolText(res))
	require.Len(t, out.Categories, 2)
	assert.Equal(t, "priority::low", out.Categories[0].Values[1].Label)
	assert.True(t, out.Categories[1].Multiple)
}

func Test_ListSprints(t *testing.T) {
	t.Run("enabled", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead)
		m.expectToolCall()
		p := newPlanning(t, m, true)
		p.visible(m)
		m.projects.On("ListSprints", mock.Anything, p.projectID, projects.ListSprintsParams{
			Upcoming: mcp.DefaultUpcomingSprints, Limit: mcp.DefaultLimit,
		}).Return([]projects.Sprint{{Number: 4, Current: true, TasksCount: 3}}, int64(7), nil).Once()
		var out mcp.ListSprintsOutput
		res := call(t, h, "list_sprints", map[string]any{"project": p.projectID.String()}, &out)
		require.False(t, res.IsError, toolText(res))
		assert.True(t, out.Enabled)
		assert.Equal(t, int32(4), out.Current)
		require.Len(t, out.Sprints, 1)
		assert.Equal(t, int64(3), out.Sprints[0].Tasks)
	})
	t.Run("disabled", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead)
		m.expectToolCall()
		p := newPlanning(t, m, false)
		p.visible(m)
		var out mcp.ListSprintsOutput
		res := call(t, h, "list_sprints", map[string]any{"project": p.projectID.String()}, &out)
		require.False(t, res.IsError, toolText(res))
		assert.False(t, out.Enabled)
		assert.Empty(t, out.Sprints)
	})
}

func Test_ListMilestones(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.expectToolCall()
	p := newPlanning(t, m, true)
	p.visible(m)
	var out mcp.ListMilestonesOutput
	res := call(t, h, "list_milestones", map[string]any{"project": p.projectID.String()}, &out)
	require.False(t, res.IsError, toolText(res))
	require.Len(t, out.Milestones, 1)
	assert.Equal(t, "V1", out.Milestones[0].Name)
}

func Test_ListProjectMembers(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.expectToolCall()
	m.expectNicknames(false)
	p := newPlanning(t, m, true)
	p.visible(m)
	m.projects.On("SearchMembers", mock.Anything, mock.MatchedBy(func(s projects.SearchMembersParams) bool {
		return s.Project == p.projectID && s.Text != nil && *s.Text == "grace"
	})).Return([]projects.ProjectMember{
		{
			UserID: userID, Email: "grace@example.com", FirstName: "Grace", LastName: "Hopper", IsAdmin: true,
			Direct: true, GroupMember: true, GroupAdmin: true,
		},
		{UserID: grantID, Email: "ada@example.com", GroupMember: true},
	}, int64(2), nil).Once()
	var out mcp.ListProjectMembersOutput
	res := call(t, h, "list_project_members", map[string]any{"project": p.projectID.String(), "query": "grace"}, &out)
	require.False(t, res.IsError, toolText(res))
	require.Len(t, out.Members, 2)
	assert.Equal(t, "Grace Hopper", out.Members[0].Name)
	assert.True(t, out.Members[0].Admin)
	assert.Equal(t, []string{"project", "group"}, out.Members[0].MemberVia)
	assert.Equal(t, []string{"group"}, out.Members[0].AdminVia, "an admin through the group only")
	assert.Equal(t, []string{"group"}, out.Members[1].MemberVia)
	assert.Nil(t, out.Members[1].AdminVia, "not an admin")
}

func Test_GetTaskHistory(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.expectToolCall()
	m.expectNicknames(false)
	p := newPlanning(t, m, true)
	taskID, parentID, goneID := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	m.projects.On("VisibleTask", mock.Anything, mock.Anything, mock.Anything, taskID).Return(p.project, projects.Task{
		ID: taskID, Number: 5, Name: "Sub", ParentTask: types.NewNullIDV7FromIDV7(&parentID),
	}, nil).Once()
	m.projects.On("ListActivities", mock.Anything, mock.MatchedBy(func(a projects.ListActivitiesParams) bool {
		return a.Project == p.projectID && a.Subject == nil && a.SubjectID != nil && *a.SubjectID == taskID
	})).Return([]projects.Activity{
		{
			User:      types.NewNullIDV7FromIDV7(&userID),
			Action:    repository.ProjectActivityActionUpdate,
			Details:   new("status"),
			CreatedAt: time.Now(),
			// A status since deleted, to one still there.
			StatusFrom: &projects.ActivityStatus{ID: goneID},
			StatusTo:   &projects.ActivityStatus{ID: p.doing, Name: new("Doing")},
		},
		{
			User:      types.NewNullIDV7FromIDV7(&userID),
			Action:    repository.ProjectActivityActionCreate,
			CreatedAt: time.Now(),
			ViaApp:    &viaapp.Mark{Name: "Claude"},
		},
		{
			User:      types.NewNullIDV7FromIDV7(&userID),
			Action:    repository.ProjectActivityActionUpdate,
			Details:   new("parent"),
			CreatedAt: time.Now(),
			Parent:    &projects.ActivityParent{ID: parentID, Number: new(int64(120)), Name: new("Ship it")},
		},
		{
			User:      types.NewNullIDV7FromIDV7(&userID),
			Action:    repository.ProjectActivityActionUpdate,
			Details:   new("parent"),
			CreatedAt: time.Now(),
			Parent:    &projects.ActivityParent{ID: parentID},
		},
		// A former member, erased from the workspace.
		{Action: repository.ProjectActivityActionComplete, CreatedAt: time.Now()},
		// Back to todo.
		{
			User:       types.NewNullIDV7FromIDV7(&userID),
			Action:     repository.ProjectActivityActionUpdate,
			Details:    new("status"),
			CreatedAt:  time.Now(),
			StatusFrom: &projects.ActivityStatus{ID: p.doing, Name: new("Doing")},
		},
	}, int64(6), nil).Once()
	var out mcp.GetTaskHistoryOutput
	res := call(t, h, "get_task_history", map[string]any{"task": taskID.String()}, &out)
	require.False(t, res.IsError, toolText(res))
	require.Len(t, out.Entries, 6)
	assert.Nil(t, out.Entries[4].User, "a former member")
	assert.Empty(t, out.Entries[0].Parent)
	assert.Equal(t, "#120 Ship it", out.Entries[2].Parent)
	assert.Equal(t, parentID.String(), out.Entries[3].Parent, "the id once the parent is deleted")
	assert.Equal(t, "update", out.Entries[0].Action)
	assert.Equal(t, "status", out.Entries[0].Field)
	assert.Equal(t, "Ada Lovelace", out.Entries[0].User.Name)
	assert.Empty(t, out.Entries[0].ViaApp)
	assert.Equal(t, "Claude", out.Entries[1].ViaApp)
	assert.Equal(t, goneID.String(), out.Entries[0].From, "the id of a deleted status")
	assert.Equal(t, "Doing", out.Entries[0].To)
	assert.Equal(t, "Doing", out.Entries[5].From)
	assert.Equal(t, "todo", out.Entries[5].To)
	assert.Empty(t, out.Entries[1].From, "no status change")
	assert.Empty(t, out.Entries[1].To)
}

func Test_ListTaskStatuses_Scopes(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.expectToolCall()
	projectID, ownID, groupStatusID, groupID := types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random(), types.NewIDV7Random()
	m.projects.On("VisibleProject", mock.Anything, mock.Anything, mock.Anything, projectID).
		Return(testProject(t, projectID, false, userID), nil).Once()
	m.projects.On("ListTaskStatuses", mock.Anything, projectID).Return([]projects.TaskStatus{
		{ID: ownID, Project: projectID, Name: "Doing"},
		{ID: groupStatusID, Group: types.NewNullIDV7FromIDV7(&groupID), Name: "Review", Completes: true},
	}, nil).Once()
	var out mcp.ListTaskStatusesOutput
	res := call(t, h, "list_task_statuses", map[string]any{"project": projectID.String()}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.Equal(t, []mcp.TaskStatus{
		{ID: "todo", Name: "To do"},
		{ID: ownID.String(), Name: "Doing", Scope: "project"},
		{ID: groupStatusID.String(), Name: "Review", Scope: "group", Completes: true},
	}, out.Statuses)
}

func Test_MoveTask(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	m.expectNicknames(false)
	p := newPlanning(t, m, true)
	taskID, afterID := types.NewIDV7Random(), types.NewIDV7Random()
	task := projects.Task{ID: taskID, Number: 3, Project: p.projectID, Name: "Ship it"}
	m.projects.On("VisibleTask", mock.Anything, mock.Anything, mock.Anything, taskID).
		Return(p.project, task, nil).
		Once()
	m.projects.On("GetTaskByNumber", mock.Anything, mock.Anything, int64(12)).
		Return(projects.Task{ID: afterID}, nil).Once()
	moved := task
	moved.Status = types.NewNullIDV7FromIDV7(&p.doing)
	m.db.ExpectBegin()
	m.projects.On("MoveTask", mock.Anything, projects.MoveTaskParams{
		Task: taskID, Status: types.Patch[types.IDV7]{Set: true, Value: &p.doing}, After: &afterID,
		Reopen: true, Actor: new(userID),
	}, mock.Anything).Return(moved, nil).Once()
	m.db.ExpectCommit()
	var out mcp.Task
	res := call(t, h, "move_task", map[string]any{
		"task": taskID.String(), "status": "Doing", "after": "#12", "reopen": true,
	}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.Equal(t, "Doing", out.Status.Name)
}

func Test_MoveTask_Parent(t *testing.T) {
	for _, tc := range []struct {
		name   string
		parent string
		want   func(parentID types.IDV7) types.Patch[types.IDV7]
	}{
		{"under a task by number", "#7", func(id types.IDV7) types.Patch[types.IDV7] {
			return types.Patch[types.IDV7]{Set: true, Value: &id}
		}},
		{"none makes it a task of its own", "none", func(types.IDV7) types.Patch[types.IDV7] {
			return types.Patch[types.IDV7]{Set: true}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, m := getHandler(t)
			m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
			m.expectToolCall()
			m.expectNicknames(false)
			p := newPlanning(t, m, true)
			taskID, parentID := types.NewIDV7Random(), types.NewIDV7Random()
			task := projects.Task{ID: taskID, Number: 3, Project: p.projectID, Name: "Ship it"}
			m.projects.On("VisibleTask", mock.Anything, mock.Anything, mock.Anything, taskID).
				Return(p.project, task, nil).
				Once()
			m.projects.On("GetTaskByNumber", mock.Anything, mock.Anything, int64(7)).
				Return(projects.Task{ID: parentID}, nil).Maybe()
			m.db.ExpectBegin()
			m.projects.On("MoveTask", mock.Anything, projects.MoveTaskParams{
				Task: taskID, Parent: tc.want(parentID), Actor: new(userID),
			}, mock.Anything).Return(task, nil).Once()
			m.db.ExpectCommit()
			var out mcp.Task
			res := call(t, h, "move_task", map[string]any{"task": taskID.String(), "parent": tc.parent}, &out)
			require.False(t, res.IsError, toolText(res))
		})
	}
}

func Test_MoveTask_NotMember(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	projectID, taskID := types.NewIDV7Random(), types.NewIDV7Random()
	m.projects.On("VisibleTask", mock.Anything, mock.Anything, mock.Anything, taskID).
		Return(testProject(t, projectID, false), projects.Task{ID: taskID}, nil).Once()
	res := call(t, h, "move_task", map[string]any{"task": taskID.String()}, nil)
	assert.True(t, res.IsError)
	assert.Contains(t, toolText(res), "only members")
}

func Test_ServerInstructions_Markdown(t *testing.T) {
	for _, want := range []string{"```mermaid", "- [ ]", "[!WARNING]", "<details>", "[TOC]"} {
		assert.Contains(t, mcp.MarkdownGuide, want)
	}
}

func Test_WriteTool_MarksTheApp(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	m.expectNicknames(false)
	p := newPlanning(t, m, true)
	taskID := types.NewIDV7Random()
	task := projects.Task{ID: taskID, Number: 3, Project: p.projectID, Name: "Ship it"}
	m.projects.On("VisibleTask", mock.Anything, mock.Anything, mock.Anything, taskID).
		Return(p.project, task, nil).
		Once()
	var mark *viaapp.Mark
	moved := task
	moved.CreatedViaApp = &viaapp.Mark{Name: "Cursor"}
	moved.UpdatedViaApp = &viaapp.Mark{App: new(clientID), Name: "Claude"}
	m.db.ExpectBegin()
	m.projects.On("MoveTask", mock.MatchedBy(func(ctx context.Context) bool {
		mark = viaapp.FromContext(ctx)
		return true
	}), mock.Anything, mock.Anything).Return(moved, nil).Once()
	m.db.ExpectCommit()
	var out mcp.Task
	res := call(t, h, "move_task", map[string]any{"task": taskID.String()}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.Equal(t, "Cursor", out.CreatedViaApp)
	assert.Equal(t, "Claude", out.UpdatedViaApp)
	require.NotNil(t, mark)
	assert.Equal(t, viaapp.Mark{
		App:     new(clientID),
		Name:    "Claude",
		LogoURI: new(testhelpers.TestPublicURL + "/oauth/clients/" + clientID.String() + "/logo?v=0123456789abcdef"),
	}, *mark)
}

func Test_ReadTool_NoApp(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.expectToolCall()
	p := newPlanning(t, m, true)
	p.visible(m)
	res := call(t, h, "list_labels", map[string]any{"project": p.projectID.String()}, nil)
	require.False(t, res.IsError, toolText(res))
	m.oauth.AssertNotCalled(t, "ClientByID", mock.Anything, mock.Anything)
}
