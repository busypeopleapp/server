package mcp_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/mcp"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

// projectAdmin makes the test user an admin of the project, or not.
func (p *planning) projectAdmin(admin bool) {
	p.project.On("IsAdmin", mock.Anything, userID).Return(admin, nil).Maybe()
}

func Test_GetMilestone(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.expectToolCall()
	p := newPlanning(t, m, true)
	p.visible(m)
	m.documents.On("LatestContent", mock.Anything, p.v1Description).Return(json.RawMessage(
		`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"First release"}]}]}`,
	), nil).Once()
	m.documents.On("LinkBase", mock.Anything, mock.Anything).Return(documents.LinkBase{Domain: "example"}, nil).Once()
	var out mcp.Milestone
	res := call(t, h, "get_milestone", map[string]any{"project": p.projectID.String(), "milestone": "v1"}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.Equal(t, p.v1.String(), out.ID)
	assert.Equal(t, int64(2), out.Tasks)
	assert.Equal(t, "First release", out.Description)
}

func Test_CreateMilestone(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	p := newPlanning(t, m, true)
	p.visible(m)
	p.projectAdmin(true)
	descID, milestoneID := types.NewIDV7Random(), types.NewIDV7Random()
	m.documents.On("LinkBase", mock.Anything, mock.Anything).Return(documents.LinkBase{Domain: "example"}, nil).Once()
	m.db.ExpectBegin()
	m.documents.On("CreateDescription", mock.Anything, p.projectID, documents.ProfileMilestoneDescription,
		mock.Anything, mock.Anything).Return(documents.Document{ID: descID}, nil).Once()
	m.documents.On("CreateVersion", mock.Anything, mock.MatchedBy(func(v documents.CreateVersionParams) bool {
		return v.Document == descID && len(v.Blocks) == 2
	}), mock.Anything).Return(documents.Version{}, nil).Once()
	due := time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)
	m.projects.On("CreateMilestone", mock.Anything, mock.MatchedBy(func(c projects.CreateMilestoneParams) bool {
		return c.Project == p.projectID && c.Name == "v0.11.0" && c.DueDate != nil && c.DueDate.Equal(due) &&
			c.DescriptionDocument != nil && *c.DescriptionDocument == descID && c.Actor != nil && *c.Actor == userID
	}), mock.Anything).Return(projects.Milestone{ID: milestoneID, Name: "v0.11.0", DueDate: &due}, nil).Once()
	m.db.ExpectCommit()
	var out mcp.Milestone
	res := call(t, h, "create_milestone", map[string]any{
		"project": p.projectID.String(), "name": " v0.11.0 ", "due_date": "2027-01-15",
		"description": "## Goals\n\n| Area | Owner |\n|---|---|\n| MCP | `me` |",
	}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.Equal(t, milestoneID.String(), out.ID)
	assert.Equal(t, "v0.11.0", out.Name)
	assert.Equal(t, &oauth.Target{Type: "project", ID: p.projectID.String(), Label: "Apollo"}, m.calls[0].Target)
}

func Test_CreateMilestone_EmptyDescription(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, true, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	p := newPlanning(t, m, true)
	p.visible(m)
	descID := types.NewIDV7Random()
	m.db.ExpectBegin()
	// The description document is created even when empty, as in BusyPeople.
	m.documents.On("CreateDescription", mock.Anything, p.projectID, documents.ProfileMilestoneDescription,
		mock.Anything, mock.Anything).Return(documents.Document{ID: descID}, nil).Once()
	m.projects.On("CreateMilestone", mock.Anything, mock.MatchedBy(func(c projects.CreateMilestoneParams) bool {
		return c.DueDate == nil && c.DescriptionDocument != nil && *c.DescriptionDocument == descID
	}), mock.Anything).Return(projects.Milestone{ID: types.NewIDV7Random(), Name: "Beta"}, nil).Once()
	m.db.ExpectCommit()
	res := call(t, h, "create_milestone", map[string]any{"project": p.projectID.String(), "name": "Beta"}, nil)
	require.False(t, res.IsError, toolText(res))
	m.documents.AssertNotCalled(t, "CreateVersion", mock.Anything, mock.Anything, mock.Anything)
}

func Test_CreateMilestone_Refused(t *testing.T) {
	tests := map[string]struct {
		enabled, admin bool
		want           string
	}{
		"a plain member":     {enabled: true, admin: false, want: "only admins of the project or of the workspace"},
		"milestones are off": {enabled: false, admin: true, want: "milestones are disabled"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			h, m := getHandler(t)
			m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
			m.expectToolCall()
			p := newPlanning(t, m, tt.enabled)
			p.visible(m)
			p.projectAdmin(tt.admin)
			res := call(t, h, "create_milestone", map[string]any{"project": p.projectID.String(), "name": "V2"}, nil)
			assert.True(t, res.IsError)
			assert.Contains(t, toolText(res), tt.want)
			m.projects.AssertNotCalled(t, "CreateMilestone", mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

func Test_CreateMilestone_UsedName(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	p := newPlanning(t, m, true)
	p.visible(m)
	p.projectAdmin(true)
	m.db.ExpectBegin()
	m.documents.On("CreateDescription", mock.Anything, p.projectID, documents.ProfileMilestoneDescription,
		mock.Anything, mock.Anything).Return(documents.Document{ID: types.NewIDV7Random()}, nil).Once()
	m.projects.On("CreateMilestone", mock.Anything, mock.Anything, mock.Anything).
		Return(projects.Milestone{}, projects.ErrUsedMilestoneName).Once()
	m.db.ExpectRollback()
	res := call(t, h, "create_milestone", map[string]any{"project": p.projectID.String(), "name": "V1"}, nil)
	assert.True(t, res.IsError)
	assert.Contains(t, toolText(res), "already has this name")
}

func Test_UpdateMilestone(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	p := newPlanning(t, m, true)
	p.visible(m)
	p.projectAdmin(true)
	m.documents.On("LinkBase", mock.Anything, mock.Anything).Return(documents.LinkBase{Domain: "example"}, nil).Once()
	m.db.ExpectBegin()
	m.documents.On("CreateVersion", mock.Anything, mock.MatchedBy(func(v documents.CreateVersionParams) bool {
		return v.Document == p.v1Description && len(v.Blocks) == 1 &&
			strings.Contains(string(v.Blocks[0].Content), "Shipped")
	}), mock.Anything).Return(documents.Version{}, nil).Once()
	m.projects.On("UpdateMilestone", mock.Anything, p.v1, mock.MatchedBy(func(u projects.UpdateMilestoneParams) bool {
		return u.Name != nil && *u.Name == "V1.0" && u.DueDate.Set && u.DueDate.Value == nil &&
			u.DescriptionDocument == nil
	}), mock.Anything).Return(projects.Milestone{ID: p.v1, Name: "V1.0"}, nil).Once()
	done := time.Date(2026, 12, 11, 17, 0, 0, 0, time.UTC)
	m.projects.On("SetMilestoneCompleted", mock.Anything, p.v1, true, new(userID), mock.Anything).
		Return(projects.Milestone{ID: p.v1, Name: "V1.0", CompletedAt: &done}, nil).Once()
	m.db.ExpectCommit()
	var out mcp.Milestone
	res := call(t, h, "update_milestone", map[string]any{
		"project": p.projectID.String(), "milestone": p.v1.String(), "name": "V1.0", "due_date": "",
		"description": "Shipped", "completed": true,
	}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.Equal(t, "V1.0", out.Name)
	require.NotNil(t, out.CompletedAt)
	assert.True(t, out.CompletedAt.Equal(done))
}

func Test_UpdateMilestone_ReopenOnly(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, true, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	p := newPlanning(t, m, true)
	p.visible(m)
	m.db.ExpectBegin()
	m.projects.On("SetMilestoneCompleted", mock.Anything, p.v1, false, new(userID), mock.Anything).
		Return(projects.Milestone{ID: p.v1, Name: "V1"}, nil).Once()
	m.db.ExpectCommit()
	res := call(t, h, "update_milestone", map[string]any{
		"project": p.projectID.String(), "milestone": "V1", "completed": false,
	}, nil)
	require.False(t, res.IsError, toolText(res))
	m.projects.AssertNotCalled(t, "UpdateMilestone", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func Test_UpdateMilestone_Invalid(t *testing.T) {
	tests := map[string]struct {
		args map[string]any
		want string
	}{
		"nothing to change": {args: map[string]any{"milestone": "V1"}, want: "nothing to change"},
		"an unknown milestone": {
			args: map[string]any{"milestone": "V9", "completed": true}, want: "no milestone \"V9\"",
		},
		"a bad due date": {args: map[string]any{"milestone": "V1", "due_date": "soon"}, want: "due_date"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			h, m := getHandler(t)
			m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
			m.expectToolCall()
			p := newPlanning(t, m, true)
			p.project.On("IsAdmin", mock.Anything, userID).Return(true, nil).Maybe()
			m.projects.On("VisibleProject", mock.Anything, mock.Anything, mock.Anything, p.projectID).
				Return(p.project, nil).Maybe()
			tt.args["project"] = p.projectID.String()
			res := call(t, h, "update_milestone", tt.args, nil)
			assert.True(t, res.IsError)
			assert.Contains(t, toolText(res), tt.want)
		})
	}
}

func Test_DeleteMilestone(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	p := newPlanning(t, m, true)
	p.visible(m)
	p.projectAdmin(true)
	m.projects.On("DeleteMilestone", mock.Anything, p.v1, new(userID)).Return(nil).Once()
	var out mcp.DeleteMilestoneOutput
	res := call(t, h, "delete_milestone", map[string]any{"project": p.projectID.String(), "milestone": "v1"}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.Equal(t, mcp.DeleteMilestoneOutput{Deleted: true, Name: "V1", Tasks: 2}, out)
	assert.Equal(t, &oauth.Target{Type: "project", ID: p.projectID.String(), Label: "Apollo"}, m.calls[0].Target)
}

func Test_DeleteMilestone_Refused(t *testing.T) {
	tests := map[string]struct {
		enabled, admin, byID bool
		milestone            string
		err                  error
		want                 string
	}{
		"a plain member": {
			enabled: true, milestone: "V1", want: "only admins of the project or of the workspace",
		},
		"milestones are off": {admin: true, milestone: "V1", want: "milestones are disabled"},
		"an unknown milestone": {
			enabled: true, admin: true, milestone: "V9", want: `no milestone "V9"`,
		},
		"deleted meanwhile": {
			enabled: true, admin: true, byID: true, err: projects.ErrNoSuchMilestone, want: "no such milestone",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			h, m := getHandler(t)
			m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
			m.expectToolCall()
			p := newPlanning(t, m, tt.enabled)
			p.visible(m)
			p.projectAdmin(tt.admin)
			if tt.err != nil {
				m.projects.On("DeleteMilestone", mock.Anything, p.v1, new(userID)).Return(tt.err).Once()
			}
			milestone := tt.milestone
			if tt.byID {
				milestone = p.v1.String()
			}
			res := call(t, h, "delete_milestone", map[string]any{
				"project": p.projectID.String(), "milestone": milestone,
			}, nil)
			assert.True(t, res.IsError)
			assert.Contains(t, toolText(res), tt.want)
			if tt.err == nil {
				m.projects.AssertNotCalled(t, "DeleteMilestone", mock.Anything, mock.Anything, mock.Anything)
			}
		})
	}
}
