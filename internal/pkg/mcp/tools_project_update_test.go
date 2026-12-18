package mcp_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/mcp"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/projects"
)

func Test_UpdateProject(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	p := newPlanning(t, m, false)
	p.visible(m)
	p.projectAdmin(true)
	updated := testProject(t, p.projectID, false)
	updated.On("Slug").Return("apollo").Once()
	updated.On("Description").Return("To the moon").Once()
	updated.On("OpenedTasksCount").Return(int64(4)).Once()
	updated.On("MemberCount").Return(int64(2)).Once()
	updated.On("MilestonesEnabled").Return(true).Once()
	updated.On("Sprints").Return(projects.SprintSettings{}).Once()
	m.projects.On("Update", mock.Anything, p.projectID, projects.UpdateParams{
		Name:              new("Apollo"),
		Description:       new("To the moon"),
		MilestonesEnabled: new(true),
		Admin:             new(userID),
	}).Return(updated, nil).Once()
	var out mcp.UpdateProjectOutput
	res := call(t, h, "update_project", map[string]any{
		"project": p.projectID.String(), "name": " Apollo ", "description": "To the moon\n", "milestones_enabled": true,
	}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.Equal(t, "Apollo", out.Name)
	assert.Equal(t, "To the moon", out.Description)
	assert.Equal(t, int64(4), out.OpenTasks)
	assert.True(t, out.MilestonesEnabled)
	assert.False(t, out.SprintsEnabled)
	assert.Equal(t, &oauth.Target{Type: "project", ID: p.projectID.String(), Label: "Apollo"}, m.calls[0].Target)
}

func Test_UpdateProject_Invalid(t *testing.T) {
	tests := map[string]struct {
		args map[string]any
		want string
	}{
		"nothing to change":  {args: map[string]any{}, want: "nothing to change"},
		"a blank name":       {args: map[string]any{"name": "  "}, want: "name is required"},
		"a long name":        {args: map[string]any{"name": strings.Repeat("a", 129)}, want: "128 characters"},
		"a long description": {args: map[string]any{"description": strings.Repeat("a", 1025)}, want: "1024 characters"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			h, m := getHandler(t)
			m.expectCaller(t, true, mcp.ScopeRead, mcp.ScopeWrite)
			m.expectToolCall()
			p := newPlanning(t, m, true)
			tt.args["project"] = p.projectID.String()
			res := call(t, h, "update_project", tt.args, nil)
			assert.True(t, res.IsError)
			assert.Contains(t, toolText(res), tt.want)
			m.projects.AssertNotCalled(t, "Update", mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

func Test_UpdateProject_Refused(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	p := newPlanning(t, m, false)
	p.visible(m)
	p.projectAdmin(false)
	res := call(
		t,
		h,
		"update_project",
		map[string]any{"project": p.projectID.String(), "milestones_enabled": true},
		nil,
	)
	assert.True(t, res.IsError)
	assert.Contains(t, toolText(res), "only admins")
	m.projects.AssertNotCalled(t, "Update", mock.Anything, mock.Anything, mock.Anything)
}
