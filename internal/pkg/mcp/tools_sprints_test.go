package mcp_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/mcp"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

// sprintsOn are the settings of two-week sprints from Monday 2027-01-04,
// the third one current.
func sprintsOn() projects.SprintSettings {
	return projects.SprintSettings{
		Enabled:    true,
		StartDay:   new(time.Monday),
		LengthDays: new(int32(14)),
		BeginDate:  new(time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC)),
		Current:    3,
	}
}

// updatedProject is the project as Update returns it, with these sprint
// settings.
func updatedProject(t testing.TB, id types.IDV7, s projects.SprintSettings) projects.Project {
	t.Helper()
	p := testProject(t, id, false)
	p.On("Sprints").Return(s).Maybe()
	return p
}

func Test_UpdateSprintSettings_TurnOn(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	p := newPlanning(t, m, false)
	p.visible(m)
	p.projectAdmin(true)
	begin := time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC)
	m.projects.On("Update", mock.Anything, p.projectID, projects.UpdateParams{
		Sprints: projects.SprintSettingsParams{
			Enabled: new(true), StartDay: new(time.Monday), LengthDays: new(int32(14)), BeginDate: &begin,
		},
		Admin: new(userID),
	}).Return(updatedProject(t, p.projectID, sprintsOn()), nil).Once()
	m.projects.On("GetSprint", mock.Anything, p.projectID, int32(3)).
		Return(projects.Sprint{Number: 3, Current: true, TasksCount: 5}, nil).Once()
	var out mcp.SprintSettings
	res := call(t, h, "update_sprint_settings", map[string]any{
		"project": p.projectID.String(), "enabled": true, "length_days": 14, "begin_date": "2027-01-04",
	}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.Equal(t, "monday", out.StartDay, "begin_date alone sets the start day")
	assert.Equal(t, int32(14), out.LengthDays)
	assert.Equal(t, "2027-01-04", out.BeginDate)
	require.NotNil(t, out.Current)
	assert.Equal(t, int32(3), out.Current.Number)
	assert.Equal(t, int64(5), out.Current.Tasks)
	assert.Equal(t, &oauth.Target{Type: "project", ID: p.projectID.String(), Label: "Apollo"}, m.calls[0].Target)
}

func Test_UpdateSprintSettings_TurnOff(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, true, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	p := newPlanning(t, m, true)
	p.visible(m)
	off := sprintsOn()
	off.Enabled = false
	m.projects.On("Update", mock.Anything, p.projectID, projects.UpdateParams{
		Sprints: projects.SprintSettingsParams{Enabled: new(false)}, Admin: new(userID),
	}).Return(updatedProject(t, p.projectID, off), nil).Once()
	var out mcp.SprintSettings
	res := call(t, h, "update_sprint_settings", map[string]any{"project": p.projectID.String(), "enabled": false}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.False(t, out.Enabled)
	assert.Equal(t, int32(14), out.LengthDays, "the settings are kept")
	assert.Nil(t, out.Current)
	m.projects.AssertNotCalled(t, "GetSprint", mock.Anything, mock.Anything, mock.Anything)
}

func Test_UpdateSprintSettings_Missing(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, true, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	p := newPlanning(t, m, false)
	p.visible(m)
	m.projects.On("Update", mock.Anything, p.projectID, projects.UpdateParams{
		Sprints: projects.SprintSettingsParams{Enabled: new(true)}, Admin: new(userID),
	}).Return(nil, projects.ErrInvalidSprintSettings).Once()
	res := call(t, h, "update_sprint_settings", map[string]any{"project": p.projectID.String(), "enabled": true}, nil)
	assert.True(t, res.IsError)
	assert.Contains(t, toolText(res), "give the ones the project does not have yet")
}

func Test_UpdateSprintSettings_Invalid(t *testing.T) {
	tests := map[string]struct {
		args map[string]any
		want string
	}{
		"nothing to change": {args: map[string]any{}, want: "nothing to change"},
		"a bad day":         {args: map[string]any{"start_day": "someday"}, want: "monday to sunday"},
		"a bad date":        {args: map[string]any{"begin_date": "04/01/2027"}, want: "YYYY-MM-DD"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			h, m := getHandler(t)
			m.expectCaller(t, true, mcp.ScopeRead, mcp.ScopeWrite)
			m.expectToolCall()
			p := newPlanning(t, m, true)
			tt.args["project"] = p.projectID.String()
			res := call(t, h, "update_sprint_settings", tt.args, nil)
			assert.True(t, res.IsError)
			assert.Contains(t, toolText(res), tt.want)
			m.projects.AssertNotCalled(t, "Update", mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

func Test_UpdateSprintSettings_StartDayMismatch(t *testing.T) {
	tests := map[string]struct {
		args map[string]any
		want string
	}{
		"a start day off the kept begin date": {
			args: map[string]any{"start_day": " Tuesday "},
			want: "start_day tuesday does not match the begin date 2027-01-04, a monday: give a begin_date on a tuesday too",
		},
		"a begin date off the given start day": {
			args: map[string]any{"start_day": "monday", "begin_date": "2027-01-05"},
			want: "begin_date 2027-01-05 is a tuesday, not a monday",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			h, m := getHandler(t)
			m.expectCaller(t, true, mcp.ScopeRead, mcp.ScopeWrite)
			m.expectToolCall()
			projectID := types.NewIDV7Random()
			m.projects.On("VisibleProject", mock.Anything, mock.Anything, mock.Anything, projectID).
				Return(updatedProject(t, projectID, sprintsOn()), nil).Once()
			tt.args["project"] = projectID.String()
			res := call(t, h, "update_sprint_settings", tt.args, nil)
			assert.True(t, res.IsError)
			assert.Contains(t, toolText(res), tt.want)
			m.projects.AssertNotCalled(t, "Update", mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

func Test_UpdateSprintSettings_Refused(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	p := newPlanning(t, m, true)
	p.visible(m)
	p.projectAdmin(false)
	res := call(t, h, "update_sprint_settings", map[string]any{"project": p.projectID.String(), "enabled": false}, nil)
	assert.True(t, res.IsError)
	assert.Contains(t, toolText(res), "only admins")
	m.projects.AssertNotCalled(t, "Update", mock.Anything, mock.Anything, mock.Anything)
}

func Test_ListSprints_Settings(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.expectToolCall()
	off := sprintsOn()
	off.Enabled = false
	projectID := types.NewIDV7Random()
	project := updatedProject(t, projectID, off)
	m.projects.On("VisibleProject", mock.Anything, mock.Anything, mock.Anything, projectID).Return(project, nil).Once()
	var out mcp.ListSprintsOutput
	res := call(t, h, "list_sprints", map[string]any{"project": projectID.String()}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.False(t, out.Enabled)
	assert.Equal(t, "monday", out.StartDay, "the settings show while sprints are off, to turn them on again")
	assert.Equal(t, "2027-01-04", out.BeginDate)
}

func Test_CloseSprint(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, true, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	p := newPlanning(t, m, true)
	p.visible(m)
	m.projects.On("CloseSprint", mock.Anything, p.projectID, new(userID)).
		Return(projects.Sprint{Number: 5, Current: true, TasksCount: 3}, nil).Once()
	var out mcp.Sprint
	res := call(t, h, "close_sprint", map[string]any{"project": p.projectID.String()}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.Equal(t, int32(5), out.Number)
	assert.True(t, out.Current)
	assert.Equal(t, int64(3), out.Tasks)
}

func Test_CloseSprint_Refused(t *testing.T) {
	tests := map[string]struct {
		admin bool
		err   error
		want  string
	}{
		"a plain member":           {admin: false, want: "only admins of the project or of the workspace"},
		"sprints are off":          {admin: true, err: projects.ErrSprintsDisabled, want: "sprints are disabled"},
		"closed by someone before": {admin: true, err: projects.ErrSprintAlreadyClosed, want: "closed meanwhile"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			h, m := getHandler(t)
			m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
			m.expectToolCall()
			p := newPlanning(t, m, true)
			p.visible(m)
			p.projectAdmin(tt.admin)
			if tt.err != nil {
				m.projects.On("CloseSprint", mock.Anything, p.projectID, new(userID)).
					Return(projects.Sprint{}, tt.err).Once()
			}
			res := call(t, h, "close_sprint", map[string]any{"project": p.projectID.String()}, nil)
			assert.True(t, res.IsError)
			assert.Contains(t, toolText(res), tt.want)
		})
	}
}
