package projects_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/labels"
	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandleGetMyTasks(t *testing.T) {
	wsID, userID, pid := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	category, value := types.NewIDV7Random(), types.NewIDV7Random()
	sprint, milestone, parent := int32(2), types.NewIDV7Random(), types.NewIDV7Random()
	task := projectsPkg.MyTask{
		Task: projectsPkg.Task{
			ID: types.NewIDV7Random(), Project: pid, Name: "Write the specs", Number: 12,
			Sprint: &sprint, Milestone: types.NewNullIDV7FromIDV7(&milestone),
			Labels: []labels.Label{{Category: category, Value: value}},
		},
		Project: projectsPkg.ProjectRef{ID: pid, Name: "Web", Slug: "web", SprintsEnabled: true},
		Parent: &projectsPkg.TaskParent{
			ID: parent, Number: 120, Name: "Ship release 0.4", SubTasksCount: 5, SubTasksDoneCount: 2,
		},
	}

	r, m := getInstance(t)
	m.projects.On("MyTasks", mock.Anything, mock.MatchedBy(func(p projectsPkg.MyTasksParams) bool {
		return p.Workspace == wsID && p.User == userID && p.CurrentSprint && p.Limit == projects.MyTasksPageSize &&
			p.DueBefore != nil
	}), mock.Anything).Return([]projectsPkg.MyTask{task}, int64(1), nil).Once()
	m.projects.On("ProjectsLabelCategories", mock.Anything, []types.IDV7{pid}, mock.Anything).
		Return(map[types.IDV7][]labels.Category{pid: {{ID: category, Name: "Size",
			Values: []labels.Value{{ID: value, Name: "L"}}}}}, nil).Once()

	in := projects.GetMyTasksInput{Sprint: "current", DueBefore: new(time.Now())}
	in.WorkspaceID, in.User = wsID, testhelpers.GetTestUser(t, userID)
	resp, err := r.HandleGetMyTasks(t.Context(), in)
	require.NoError(t, err)
	out, ok := resp.Response.(projects.MyTasksOutput)
	require.True(t, ok)
	require.Len(t, out.List, 1)
	got := out.List[0]
	assert.Equal(t, uint32(2), *got.Sprint, "sprints on: the sprint shows")
	assert.False(t, got.Milestone.Valid, "milestones off: the milestone is hidden")
	require.Len(t, got.Labels, 1)

	raw, err := json.Marshal(got)
	require.NoError(t, err)
	var shape map[string]any
	require.NoError(t, json.Unmarshal(raw, &shape))
	assert.Equal(t, map[string]any{"id": pid.String(), "name": "Web", "slug": "web"}, shape["project"],
		"project is the project, not its id")
	assert.Equal(t, map[string]any{
		"id": parent.String(), "number": float64(120), "name": "Ship release 0.4",
		"sub_tasks_count": float64(5), "sub_tasks_done_count": float64(2),
	}, shape["parent"], "a sub-task names its parent, with its progress")
}
