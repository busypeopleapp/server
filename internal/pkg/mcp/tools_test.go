package mcp_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/customemoji"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/mcp"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
)

// testProject is a project the test user is a member of, unless told.
func testProject(t testing.TB, id types.IDV7, archived bool, members ...types.IDV7) *projectsMocks.Project {
	t.Helper()
	p := projectsMocks.NewProject(t)
	p.On("ID").Return(id).Maybe()
	p.On("Name").Return("Apollo").Maybe()
	p.On("Private").Return(false).Maybe()
	var at *time.Time
	if archived {
		at = new(time.Now())
	}
	p.On("ArchivedAt").Return(at).Maybe()
	p.On("Group").Return((*types.IDV7)(nil)).Maybe()
	p.On("StatusesFromGroup").Return(false).Maybe()
	for _, u := range members {
		p.On("IsMember", mock.Anything, u).Return(true, nil).Maybe()
	}
	p.On("IsMember", mock.Anything, mock.Anything).Return(false, nil).Maybe()
	return p
}

func Test_GetTask_ByNumber(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.expectToolCall()
	m.expectNicknames(false)
	projectID, taskID, statusID, descID := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random()
	task := projects.Task{
		ID: taskID, Number: 42, Project: projectID, Name: "Land on the moon",
		Status:              types.NewNullIDV7FromIDV7(&statusID),
		Assignee:            types.NewNullIDV7FromIDV7(&userID),
		DescriptionDocument: types.NewNullIDV7FromIDV7(&descID),
	}
	m.projects.On("GetTaskByNumber", mock.Anything, mock.Anything, int64(42)).Return(task, nil).Once()
	m.projects.On("VisibleTask", mock.Anything, mock.Anything, mock.Anything, taskID).
		Return(testProject(t, projectID, false), task, nil).Once()
	m.projects.On("ListTaskStatuses", mock.Anything, projectID).
		Return([]projects.TaskStatus{{ID: statusID, Name: "Doing"}}, nil).Once()
	m.documents.On("LatestContent", mock.Anything, descID).Return(json.RawMessage(
		`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"One small step"}]}]}`,
	), nil).Once()
	m.documents.On("LinkBase", mock.Anything, mock.Anything).Return(documents.LinkBase{Domain: "example"}, nil).Once()
	var out mcp.Task
	res := call(t, h, "get_task", map[string]any{"task": "#42"}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.Equal(t, "#42", out.Number)
	assert.Equal(t, mcp.TaskStatus{ID: statusID.String(), Name: "Doing"}, out.Status)
	require.NotNil(t, out.Assignee)
	assert.Equal(t, "Ada Lovelace", out.Assignee.Name)
	assert.Contains(t, out.Description, "One small step")
	assert.Equal(t, &oauth.Target{Type: "task", ID: taskID.String(), Label: "#42 Land on the moon"}, m.calls[0].Target)
}

func Test_GetTask_StatusCompletes(t *testing.T) {
	for _, completes := range []bool{true, false} {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead)
		m.expectToolCall()
		m.expectNicknames(false)
		projectID, taskID, statusID := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		task := projects.Task{
			ID: taskID, Number: 42, Project: projectID, Name: "Land on the moon",
			Status: types.NewNullIDV7FromIDV7(&statusID),
		}
		m.projects.On("GetTaskByNumber", mock.Anything, mock.Anything, int64(42)).Return(task, nil).Once()
		m.projects.On("VisibleTask", mock.Anything, mock.Anything, mock.Anything, taskID).
			Return(testProject(t, projectID, false), task, nil).Once()
		m.projects.On("ListTaskStatuses", mock.Anything, projectID).
			Return([]projects.TaskStatus{{ID: statusID, Name: "Done", Completes: completes}}, nil).Once()
		var out mcp.Task
		res := call(t, h, "get_task", map[string]any{"task": "#42"}, &out)
		require.False(t, res.IsError, toolText(res))
		assert.Equal(t, mcp.TaskStatus{ID: statusID.String(), Name: "Done", Completes: completes}, out.Status)
	}
}

func Test_GetTask_Hidden(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.expectToolCall()
	m.projects.On("GetTaskByNumber", mock.Anything, mock.Anything, int64(7)).
		Return(projects.Task{}, projects.ErrNoSuchTask).Once()
	res := call(t, h, "get_task", map[string]any{"task": "7"}, nil)
	assert.True(t, res.IsError)
	assert.Contains(t, toolText(res), "no such task")
}

func Test_CreateTask_AssigneeNotMember(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	projectID := types.NewIDV7Random()
	m.projects.On("VisibleProject", mock.Anything, mock.Anything, mock.Anything, projectID).
		Return(testProject(t, projectID, false, userID), nil).Once()
	res := call(t, h, "create_task", map[string]any{
		"project": projectID.String(), "name": "Build a rocket", "assignee": grantID.String(),
	}, nil)
	assert.True(t, res.IsError)
	assert.Contains(t, toolText(res), "member of the project")
}

func Test_CreateTask_ArchivedProject(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	projectID := types.NewIDV7Random()
	m.projects.On("VisibleProject", mock.Anything, mock.Anything, mock.Anything, projectID).
		Return(testProject(t, projectID, true, userID), nil).Once()
	res := call(t, h, "create_task", map[string]any{"project": projectID.String(), "name": "Late"}, nil)
	assert.True(t, res.IsError)
	assert.Contains(t, toolText(res), "archived")
	assert.Equal(t, oauth.OutcomeDenied, m.calls[0].Outcome)
}

func Test_CreateTask_RichDescription(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	m.expectNicknames(false)
	p := newPlanning(t, m, false)
	p.visible(m)
	workspaceID, pageID, descID := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	m.documents.On("LinkBase", mock.Anything, mock.Anything).
		Return(documents.LinkBase{Domain: "example", Workspace: workspaceID}, nil).Once()
	m.emoji.On("List", mock.Anything, mock.Anything).
		Return([]customemoji.Emoji{{Shortcode: "ship_it", File: types.NewIDV7Random()}}, nil).Once()
	m.db.ExpectBegin()
	m.documents.On("CreateDescription", mock.Anything, p.projectID, documents.ProfileTaskDescription, mock.Anything,
		mock.Anything).Return(documents.Document{ID: descID}, nil).Once()
	var blocks []documents.NewBlock
	m.documents.On("CreateVersion", mock.Anything, mock.MatchedBy(func(v documents.CreateVersionParams) bool {
		return v.Document == descID
	}), mock.Anything).Run(func(args mock.Arguments) {
		blocks = args.Get(1).(documents.CreateVersionParams).Blocks
	}).Return(documents.Version{}, nil).Once()
	m.projects.On("CreateTask", mock.Anything, mock.MatchedBy(func(c projects.CreateTaskParams) bool {
		return c.DescriptionDocument != nil && *c.DescriptionDocument == descID
	}), mock.Anything).Return(projects.Task{ID: types.NewIDV7Random(), Number: 1, Project: p.projectID}, nil).Once()
	m.db.ExpectCommit()
	res := call(t, h, "create_task", map[string]any{
		"project": p.projectID.String(), "name": "Rich", "description": strings.Join([]string{
			"Add **`create_milestone`** and *`close_sprint`* :ship_it: :gone:",
			"",
			"| Tool | Write |",
			"|---|---|",
			"| `list_sprints` | no |",
			"",
			"[#Spec](x-busypeople:page:example:" + workspaceID.String() + ":" + pageID.String() + ")",
			"",
			"```go",
			"x := 1",
			"```",
			"",
			"```mermaid",
			"graph TD",
			"  A-->B",
			"```",
		}, "\n"),
	}, nil)
	require.False(t, res.IsError, toolText(res))
	_, err := documents.CheckBlocks(documents.ProfileTaskDescription, blocks)
	require.NoError(t, err, "the description holds what its profile takes")
	kinds := make([]string, 0, len(blocks))
	var content strings.Builder
	for _, b := range blocks {
		kinds = append(kinds, string(b.BlockType))
		content.Write(b.Content)
	}
	assert.Equal(t, []string{"paragraph", "table", "pageLink", "codeBlock", "diagram"}, kinds)
	s := content.String()
	assert.Contains(t, s, `{"marks":[{"type":"code"}],"text":"create_milestone","type":"text"}`)
	assert.Contains(t, s, `"document":"`+pageID.String()+`"`)
	assert.Contains(t, s, `"language":"go"`)
	assert.Contains(t, s, `"kind":"mermaid"`)
	assert.Contains(t, s, `{"attrs":{"shortcode":"ship_it"},"type":"customEmoji"}`, "a custom emoji of the workspace")
	assert.Contains(t, s, `:gone:`, "an unknown shortcode stays text")
}

func Test_ListTasks_Todo(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.expectToolCall()
	projectID := types.NewIDV7Random()
	m.projects.On("VisibleProject", mock.Anything, mock.Anything, mock.Anything, projectID).
		Return(testProject(t, projectID, false), nil).Once()
	m.projects.On("ListTasks", mock.Anything, mock.MatchedBy(func(p projects.ListTasksParams) bool {
		return p.Project == projectID && p.WithStatus != nil && !*p.WithStatus && p.Limit == 5
	})).Return([]projects.Task{{ID: types.NewIDV7Random(), Number: 1, Name: "First"}}, int64(9), nil).Once()
	m.expectNicknames(false)
	var out mcp.ListTasksOutput
	res := call(t, h, "list_tasks", map[string]any{
		"project": projectID.String(), "statuses": []string{"todo"}, "limit": 5,
	}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.Equal(t, int64(9), out.Total)
	require.Len(t, out.Tasks, 1)
	assert.Equal(t, "todo", out.Tasks[0].Status.ID)
}

func Test_ListTasks_TodoAndNoneWithOthers(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.expectToolCall()
	m.expectNicknames(false)
	p := newPlanning(t, m, true)
	p.visible(m)
	ada := types.NewIDV7Random()
	m.projects.On("ListTasks", mock.Anything, mock.MatchedBy(func(l projects.ListTasksParams) bool {
		return assert.ObjectsAreEqual([]types.IDV7{p.doing}, l.Status) &&
			assert.ObjectsAreEqual(new(false), l.WithStatus) &&
			assert.ObjectsAreEqual([]types.IDV7{p.v1}, l.Milestone) &&
			assert.ObjectsAreEqual(new(false), l.WithMilestone) &&
			assert.ObjectsAreEqual([]int32{2}, l.Sprint) &&
			assert.ObjectsAreEqual(new(false), l.WithSprint) &&
			assert.ObjectsAreEqual([]types.IDV7{ada}, l.Assignee) &&
			assert.ObjectsAreEqual(new(false), l.Assigned)
	})).Return([]projects.Task{}, int64(0), nil).Once()
	res := call(t, h, "list_tasks", map[string]any{
		"project": p.projectID.String(), "statuses": []string{"todo", "Doing"}, "milestones": []string{"V1", "none"},
		"sprints": []string{"none", "2"}, "assignees": []string{ada.String()}, "unassigned": true,
	}, nil)
	require.False(t, res.IsError, toolText(res))
}

func Test_ListTasks_ParentManualOrder(t *testing.T) {
	for _, tc := range []struct {
		name, order string
		want        projects.ListTasksOrder
	}{
		{"a parent's sub-tasks default to their manual order", "", projects.OrderTasksPosition},
		{"an order given is kept", "name", projects.OrderTasksName},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, m := getHandler(t)
			m.expectCaller(t, false, mcp.ScopeRead)
			m.expectToolCall()
			projectID, parentID := types.NewIDV7Random(), types.NewIDV7Random()
			m.projects.On("VisibleProject", mock.Anything, mock.Anything, mock.Anything, projectID).
				Return(testProject(t, projectID, false), nil).Once()
			m.projects.On("ListTasks", mock.Anything, mock.MatchedBy(func(p projects.ListTasksParams) bool {
				return p.ParentTask != nil && *p.ParentTask == parentID && p.Order == tc.want
			})).Return([]projects.Task{}, int64(0), nil).Once()
			m.expectNicknames(false)
			res := call(t, h, "list_tasks", map[string]any{
				"project": projectID.String(), "parent": parentID.String(), "order": tc.order,
			}, nil)
			require.False(t, res.IsError, toolText(res))
		})
	}
}

func Test_ListTasks_Nested(t *testing.T) {
	t.Run("parents carry their matching sub-tasks", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead)
		m.expectToolCall()
		projectID := types.NewIDV7Random()
		m.projects.On("VisibleProject", mock.Anything, mock.Anything, mock.Anything, projectID).
			Return(testProject(t, projectID, false), nil).Once()
		parent, top := types.NewIDV7Random(), types.NewIDV7Random()
		m.projects.On("ListTasksNested", mock.Anything, mock.MatchedBy(func(p projects.ListTasksParams) bool {
			return p.Project == projectID && p.Name != nil && *p.Name == "alpha"
		})).Return([]projects.NestedTask{
			{
				ID: parent, Number: 1, Name: "Parent",
				SubTasks: []projects.Task{{
					ID: types.NewIDV7Random(), Number: 2, Name: "alpha", ParentTask: types.NewNullIDV7FromIDV7(&parent),
				}},
			},
			{ID: top, Number: 3, Name: "alpha top", Matches: true},
		}, int64(2), nil).Once()
		m.expectNicknames(false)
		var out mcp.ListTasksOutput
		res := call(t, h, "list_tasks", map[string]any{
			"project": projectID.String(), "query": "alpha", "sub_tasks": "nested",
		}, &out)
		require.False(t, res.IsError, toolText(res))
		assert.Equal(t, int64(2), out.Total)
		require.Len(t, out.Tasks, 2)
		assert.Equal(t, new(false), out.Tasks[0].Matches)
		require.Len(t, out.Tasks[0].MatchingSubTasks, 1)
		assert.Equal(t, "#2", out.Tasks[0].MatchingSubTasks[0].Number)
		assert.Equal(t, new(true), out.Tasks[1].Matches)
	})

	t.Run("not with a parent", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead)
		m.expectToolCall()
		projectID := types.NewIDV7Random()
		m.projects.On("VisibleProject", mock.Anything, mock.Anything, mock.Anything, projectID).
			Return(testProject(t, projectID, false), nil).Once()
		m.expectNicknames(false)
		res := call(t, h, "list_tasks", map[string]any{
			"project": projectID.String(), "sub_tasks": "nested", "parent": types.NewIDV7Random().String(),
		}, nil)
		assert.True(t, res.IsError)
		assert.Contains(t, toolText(res), "cannot be combined with parent")
	})

	t.Run("an unknown value", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead)
		m.expectToolCall()
		projectID := types.NewIDV7Random()
		m.projects.On("VisibleProject", mock.Anything, mock.Anything, mock.Anything, projectID).
			Return(testProject(t, projectID, false), nil).Once()
		m.expectNicknames(false)
		res := call(t, h, "list_tasks", map[string]any{"project": projectID.String(), "sub_tasks": "flat"}, nil)
		assert.True(t, res.IsError)
		assert.Contains(t, toolText(res), "sub_tasks is nested")
	})
}

func Test_CreateDocument_Forbidden(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	m.documents.On("AccessFolder", mock.Anything, mock.Anything, mock.Anything, types.NullIDV7{}, documents.LevelEdit).
		Return(documents.LevelView, documents.ErrForbidden).Once()
	res := call(t, h, "create_document", map[string]any{"markdown": "# Notes"}, nil)
	assert.True(t, res.IsError)
	assert.Contains(t, toolText(res), "may not change")
}

func Test_CreateEvent_DefaultCalendar(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	m.expectNicknames(false)
	calendarID, eventID := types.NewIDV7Random(), types.NewIDV7Random()
	m.calendars.On("Calendars", mock.Anything, mock.Anything, calendars.Actor{User: userID}).
		Return([]calendars.Calendar{
			{ID: types.NewIDV7Random(), Default: true, Owner: new(grantID)},
			{ID: calendarID, Default: true, Owner: new(userID)},
		}, nil).
		Once()
	start := time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)
	m.calendars.On("CreateEvent", mock.Anything, mock.Anything, calendarID, mock.MatchedBy(func(p calendars.EventParams) bool {
		return p.Title == "Standup" && p.Start.Equal(start) && p.TimeZone == "Europe/Paris" && len(p.Attendees) == 1
	}), mock.Anything).
		Return(calendars.Event{ID: eventID, Calendar: calendarID, Title: "Standup", Start: start}, nil).
		Once()
	var out mcp.Event
	res := call(t, h, "create_event", map[string]any{
		"title": "Standup", "start": "2026-03-02T10:00:00Z", "end": "2026-03-02T10:15:00Z",
		"attendees": []string{grantID.String()},
	}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.Equal(t, eventID.String(), out.ID)
}

func Test_AnswerInvitation_Invalid(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	res := call(t, h, "answer_invitation", map[string]any{
		"event": types.NewIDV7Random().String(), "answer": "needs_action",
	}, nil)
	assert.True(t, res.IsError)
	assert.Contains(t, toolText(res), "accepted, tentative or declined")
}

func Test_ListChannels_NoPrivate(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.expectToolCall()
	m.chats.On("RequireEnabled", mock.Anything, mock.Anything).Return(nil).Once()
	public := chats.ChatWithMember{
		ID:         types.NewIDV7Random(),
		Name:       "general",
		Visibility: repository.ChatVisibilityPublic,
		LastSeq:    10,
		Membership: &chats.Member{LastReadSeq: 7},
	}
	private := chats.ChatWithMember{
		ID: types.NewIDV7Random(), Visibility: repository.ChatVisibilityPrivate,
	}
	m.chats.On("ListMine", mock.Anything, mock.Anything, userID, chats.ListParams{}).
		Return([]chats.ChatWithMember{public, private}, nil).Once()
	var out mcp.ListChannelsOutput
	res := call(t, h, "list_channels", map[string]any{}, &out)
	require.False(t, res.IsError, toolText(res))
	require.Len(t, out.Channels, 1)
	assert.Equal(t, "general", out.Channels[0].Name)
	assert.Equal(t, int64(3), out.Channels[0].Unread)
}

func Test_PostMessage_Private(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	chatID := types.NewIDV7Random()
	m.chats.On("RequireReader", mock.Anything, mock.Anything, chatID, mock.Anything).Return(chats.ChatWithMember{
		ID: chatID, Visibility: repository.ChatVisibilityPrivate,
	}, nil).Once()
	res := call(t, h, "post_message", map[string]any{"channel": chatID.String(), "body": "hello"}, nil)
	assert.True(t, res.IsError)
	assert.Contains(t, toolText(res), "end-to-end encrypted")
	assert.Equal(t, oauth.OutcomeDenied, m.calls[0].Outcome)
}

func Test_PostMessage(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	m.expectNicknames(false)
	chatID := types.NewIDV7Random()
	m.chats.On("RequireReader", mock.Anything, mock.Anything, chatID, mock.Anything).Return(chats.ChatWithMember{
		ID: chatID, Name: "general", Visibility: repository.ChatVisibilityPublic,
	}, nil).Once()
	m.chats.On("Send", mock.Anything, mock.Anything, chatID, mock.MatchedBy(func(p chats.SendParams) bool {
		return p.Body == "hello" && !p.ID.Zero() && p.Actor.User == userID
	})).Return(chats.Message{ID: types.NewIDV7Random(), Chat: chatID, Author: new(userID), Body: "hello"}, nil).Once()
	var out mcp.Message
	res := call(t, h, "post_message", map[string]any{"channel": chatID.String(), "body": "hello"}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.Equal(t, "hello", out.Body)
	assert.Equal(t, "message", m.calls[0].Target.Type)
}

func Test_MarkNotificationsRead_All(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	m.notifications.On("MarkRead", mock.Anything, mock.Anything, userID, []types.IDV7{}).Return(int64(4), nil).Once()
	var out mcp.MarkNotificationsReadOutput
	res := call(t, h, "mark_notifications_read", map[string]any{}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.Equal(t, int64(4), out.Marked)
}

func Test_ReadOnlyWorkspace(t *testing.T) {
	t.Run("refuses a write", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCallerIn(t, workspaceIn(t, repository.WorkspaceStateReadOnly), false, mcp.ScopeRead, mcp.ScopeWrite)
		m.oauth.On("RecordCall", mock.Anything, mock.Anything).Run(func(args mock.Arguments) {
			m.calls = append(m.calls, args.Get(1).(oauth.CallParams))
		}).Once()
		res := call(t, h, "post_message", map[string]any{"channel": types.NewIDV7Random().String(), "body": "hi"}, nil)
		assert.True(t, res.IsError)
		assert.Contains(t, toolText(res), "read-only")
		assert.Equal(t, oauth.OutcomeDenied, m.calls[0].Outcome)
	})

	t.Run("still marks notifications read", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCallerIn(t, workspaceIn(t, repository.WorkspaceStateReadOnly), false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		m.notifications.On("MarkRead", mock.Anything, mock.Anything, userID, []types.IDV7{}).
			Return(int64(1), nil).Once()
		res := call(t, h, "mark_notifications_read", map[string]any{}, nil)
		require.False(t, res.IsError, toolText(res))
	})
}

func Test_ListNotifications(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.expectToolCall()
	m.expectNicknames(false)
	m.notifications.On("List", mock.Anything, notifications.ListParams{
		Workspace: testWorkspaceID(t), User: userID, UnreadOnly: true, Limit: mcp.DefaultLimit,
	}).Return([]notifications.Notification{
		{ID: types.NewIDV7Random(), Kind: "task.assigned", Data: json.RawMessage(`{"task":"x"}`)},
	}, int64(1), nil).Once()
	var out mcp.ListNotificationsOutput
	res := call(t, h, "list_notifications", map[string]any{"unread": true}, &out)
	require.False(t, res.IsError, toolText(res))
	require.Len(t, out.Notifications, 1)
	assert.Equal(t, map[string]any{"task": "x"}, out.Notifications[0].Data)
}

// testWorkspaceID is the id of the test workspace.
func testWorkspaceID(t testing.TB) types.IDV7 {
	t.Helper()
	id, err := types.NewIDV7("e076cc31-16e1-745c-b346-f6fd503c7bb7")
	require.NoError(t, err)
	return id
}

func Test_UpdateTask_CompletedOnly(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	m.expectNicknames(false)
	projectID, taskID := types.NewIDV7Random(), types.NewIDV7Random()
	task := projects.Task{ID: taskID, Number: 3, Project: projectID, Name: "Ship it"}
	m.projects.On("VisibleTask", mock.Anything, mock.Anything, mock.Anything, taskID).
		Return(testProject(t, projectID, false, userID), task, nil).Once()
	m.db.ExpectBegin()
	done := task
	done.CompletedAt = new(time.Now())
	m.projects.On("SetTaskCompleted", mock.Anything, taskID, true, new(userID), mock.Anything).Return(done, nil).Once()
	m.db.ExpectCommit()
	var out mcp.Task
	res := call(t, h, "update_task", map[string]any{"task": taskID.String(), "completed": true}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.NotNil(t, out.CompletedAt)
	m.projects.AssertNotCalled(t, "UpdateTask", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func Test_UpdateTask_CompleteSubTasks(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	m.expectNicknames(false)
	projectID, taskID := types.NewIDV7Random(), types.NewIDV7Random()
	// Already completed: its open sub-tasks are still completed when asked.
	task := projects.Task{ID: taskID, Number: 3, Project: projectID, Name: "Ship it", CompletedAt: new(time.Now())}
	m.projects.On("VisibleTask", mock.Anything, mock.Anything, mock.Anything, taskID).
		Return(testProject(t, projectID, false, userID), task, nil).Once()
	m.db.ExpectBegin()
	m.projects.On("CompleteTaskWithSubTasks", mock.Anything, taskID, new(userID), mock.Anything).
		Return(task, nil).
		Once()
	m.db.ExpectCommit()
	var out mcp.Task
	res := call(t, h, "update_task", map[string]any{
		"task": taskID.String(), "completed": true, "complete_sub_tasks": true,
	}, &out)
	require.False(t, res.IsError, toolText(res))
	m.projects.AssertNotCalled(t, "SetTaskCompleted", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything)
}

func Test_UpdateTask_Closed(t *testing.T) {
	projectID, taskID := types.NewIDV7Random(), types.NewIDV7Random()
	task := projects.Task{ID: taskID, Number: 3, Project: projectID, Name: "Ship it"}

	t.Run("closes the task", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		m.expectNicknames(false)
		m.projects.On("VisibleTask", mock.Anything, mock.Anything, mock.Anything, taskID).
			Return(testProject(t, projectID, false, userID), task, nil).Once()
		m.db.ExpectBegin()
		closed := task
		closed.CompletedAt, closed.Closed = new(time.Now()), true
		m.projects.On("SetTaskClosed", mock.Anything, taskID, true, new(userID), mock.Anything).
			Return(closed, nil).Once()
		m.db.ExpectCommit()
		var out mcp.Task
		res := call(t, h, "update_task", map[string]any{"task": taskID.String(), "closed": true}, &out)
		require.False(t, res.IsError, toolText(res))
		assert.True(t, out.Closed)
		assert.NotNil(t, out.CompletedAt)
	})

	t.Run("close_sub_tasks closes the open sub-tasks too", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		m.expectNicknames(false)
		m.projects.On("VisibleTask", mock.Anything, mock.Anything, mock.Anything, taskID).
			Return(testProject(t, projectID, false, userID), task, nil).Once()
		m.db.ExpectBegin()
		m.projects.On("CloseTaskWithSubTasks", mock.Anything, taskID, new(userID), mock.Anything).
			Return(task, nil).Once()
		m.db.ExpectCommit()
		var out mcp.Task
		res := call(t, h, "update_task", map[string]any{
			"task": taskID.String(), "closed": true, "close_sub_tasks": true,
		}, &out)
		require.False(t, res.IsError, toolText(res))
	})

	t.Run("completing a closed task moves it to completed", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		m.expectNicknames(false)
		closed := task
		closed.CompletedAt, closed.Closed = new(time.Now()), true
		m.projects.On("VisibleTask", mock.Anything, mock.Anything, mock.Anything, taskID).
			Return(testProject(t, projectID, false, userID), closed, nil).Once()
		m.db.ExpectBegin()
		done := closed
		done.Closed = false
		m.projects.On("SetTaskCompleted", mock.Anything, taskID, true, new(userID), mock.Anything).
			Return(done, nil).Once()
		m.db.ExpectCommit()
		var out mcp.Task
		res := call(t, h, "update_task", map[string]any{"task": taskID.String(), "completed": true}, &out)
		require.False(t, res.IsError, toolText(res))
		assert.False(t, out.Closed)
	})

	t.Run("completed and closed together are refused", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		m.projects.On("VisibleTask", mock.Anything, mock.Anything, mock.Anything, taskID).
			Return(testProject(t, projectID, false, userID), task, nil).Once()
		res := call(t, h, "update_task", map[string]any{
			"task": taskID.String(), "completed": true, "closed": true,
		}, nil)
		require.True(t, res.IsError)
		assert.Contains(t, toolText(res), "exclude each other")
		m.projects.AssertNotCalled(t, "SetTaskClosed", mock.Anything, mock.Anything, mock.Anything,
			mock.Anything, mock.Anything)
	})
}

func Test_UpdateTask_DescriptionTaskLinks(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	m.expectNicknames(false)
	projectID, taskID, descID := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	linkedID, hiddenID := types.NewIDV7Random(), types.NewIDV7Random()
	task := projects.Task{
		ID:                  taskID,
		Number:              3,
		Project:             projectID,
		Name:                "Ship it",
		DescriptionDocument: types.NewNullIDV7FromIDV7(&descID),
	}
	p := testProject(t, projectID, false, userID)
	m.projects.On("VisibleTask", mock.Anything, mock.Anything, mock.Anything, taskID).Return(p, task, nil).Once()
	m.documents.On("LinkBase", mock.Anything, mock.Anything).Return(documents.LinkBase{Domain: "example"}, nil).Once()
	// A number is read in the workspace, then checked, as an id is.
	m.projects.On("GetTaskByNumber", mock.Anything, mock.Anything, int64(7)).
		Return(projects.Task{ID: linkedID}, nil).Once()
	m.projects.On("VisibleTask", mock.Anything, mock.Anything, mock.Anything, linkedID).
		Return(p, projects.Task{ID: linkedID}, nil).Once()
	m.projects.On("VisibleTask", mock.Anything, mock.Anything, mock.Anything, hiddenID).
		Return(nil, projects.Task{}, projects.ErrNoSuchTask).Once()
	m.db.ExpectBegin()
	m.documents.On("CreateVersion", mock.Anything, mock.MatchedBy(func(v documents.CreateVersionParams) bool {
		if v.Document != descID || len(v.Blocks) != 1 {
			return false
		}
		content := string(v.Blocks[0].Content)
		return strings.Contains(content, `"task":"`+linkedID.String()+`"`) &&
			!strings.Contains(content, hiddenID.String()) && !strings.Contains(content, "{task=")
	}), mock.Anything).Return(documents.Version{}, nil).Once()
	// The new version marks the task: it is read again for the answer.
	edited := task
	edited.UpdatedAt = time.Date(2026, 12, 3, 20, 49, 11, 0, time.UTC)
	m.projects.On("GetTask", mock.Anything, taskID, mock.Anything).Return(edited, nil).Once()
	m.db.ExpectCommit()
	var out mcp.Task
	res := call(t, h, "update_task", map[string]any{
		"task": taskID.String(), "description": "- [ ] Draft {task=#7}\n- [ ] Hidden {task=" + hiddenID.String() + "}",
	}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.Equal(t, edited.UpdatedAt, out.UpdatedAt.UTC(), "the answer has the description's update time")
}

func Test_ListEvents_OwnAndShared(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.expectToolCall()
	own, shared, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	m.calendars.On("Calendars", mock.Anything, mock.Anything, mock.Anything).Return([]calendars.Calendar{
		{ID: own, Kind: repository.CalendarKindPersonal, Owner: new(userID)},
		{ID: shared, Kind: repository.CalendarKindShared},
		{ID: other, Kind: repository.CalendarKindPersonal, Owner: new(grantID)},
	}, nil).Once()
	late := time.Date(2026, 3, 2, 15, 0, 0, 0, time.UTC)
	early := late.Add(-time.Hour)
	m.calendars.On("Events", mock.Anything, mock.Anything, own, mock.Anything, mock.Anything, mock.Anything).
		Return([]calendars.Occurrence{{Event: types.NewIDV7Random(), Calendar: own, Start: late}}, nil).Once()
	m.calendars.On("Events", mock.Anything, mock.Anything, shared, mock.Anything, mock.Anything, mock.Anything).
		Return([]calendars.Occurrence{{Event: types.NewIDV7Random(), Calendar: shared, Start: early}}, nil).Once()
	var out mcp.ListEventsOutput
	res := call(t, h, "list_events", map[string]any{}, &out)
	require.False(t, res.IsError, toolText(res))
	require.Len(t, out.Events, 2)
	assert.Equal(t, shared.String(), out.Events[0].Calendar)
	assert.Equal(t, own.String(), out.Events[1].Calendar)
}

func Test_UpdateTask_Comment(t *testing.T) {
	projectID, taskID, activity := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	task := projects.Task{ID: taskID, Number: 3, Project: projectID, Name: "Ship it"}

	t.Run("a comment opens a thread on the completion, in its transaction", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		m.expectNicknames(false)
		m.projects.On("VisibleTask", mock.Anything, mock.Anything, mock.Anything, taskID).
			Return(testProject(t, projectID, false, userID), task, nil).Once()
		m.db.ExpectBegin()
		done := task
		done.CompletedAt, done.Activity = new(time.Now()), types.NewNullIDV7FromIDV7(&activity)
		m.projects.On("SetTaskCompleted", mock.Anything, taskID, true, new(userID), mock.Anything).
			Return(done, nil).Once()
		m.documents.On("LinkBase", mock.Anything, mock.Anything).
			Return(documents.LinkBase{Domain: "example"}, nil).Once()
		m.documents.On("CreateTaskThread", mock.Anything, mock.MatchedBy(func(p documents.CreateTaskThreadParams) bool {
			return p.Task.ID == taskID && p.Activity != nil && *p.Activity == activity && p.Actor == userID &&
				len(p.Body) == 1
		}), mock.Anything).Return(documents.Thread{}, nil).Once()
		m.db.ExpectCommit()

		var out mcp.Task
		res := call(t, h, "update_task", map[string]any{
			"task": taskID.String(), "completed": true, "comment": "Shipped in **0.4**",
		}, &out)
		require.False(t, res.IsError, toolText(res))
	})

	t.Run("a comment alone opens a plain thread", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		m.expectNicknames(false)
		m.projects.On("VisibleTask", mock.Anything, mock.Anything, mock.Anything, taskID).
			Return(testProject(t, projectID, false, userID), task, nil).Once()
		m.db.ExpectBegin()
		m.documents.On("LinkBase", mock.Anything, mock.Anything).
			Return(documents.LinkBase{Domain: "example"}, nil).Once()
		m.documents.On("CreateTaskThread", mock.Anything, mock.MatchedBy(func(p documents.CreateTaskThreadParams) bool {
			return p.Task.ID == taskID && p.Activity == nil
		}), mock.Anything).Return(documents.Thread{}, nil).Once()
		m.db.ExpectCommit()

		var out mcp.Task
		res := call(t, h, "update_task", map[string]any{"task": taskID.String(), "comment": "Looking into it"}, &out)
		require.False(t, res.IsError, toolText(res))
	})

	t.Run("a refused comment cancels the change", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		m.expectNicknames(false)
		m.projects.On("VisibleTask", mock.Anything, mock.Anything, mock.Anything, taskID).
			Return(testProject(t, projectID, false, userID), task, nil).Once()
		m.db.ExpectBegin()
		done := task
		done.CompletedAt, done.Activity = new(time.Now()), types.NewNullIDV7FromIDV7(&activity)
		m.projects.On("SetTaskCompleted", mock.Anything, taskID, true, new(userID), mock.Anything).
			Return(done, nil).Once()
		m.documents.On("LinkBase", mock.Anything, mock.Anything).
			Return(documents.LinkBase{Domain: "example"}, nil).Once()
		m.documents.On("CreateTaskThread", mock.Anything, mock.Anything, mock.Anything).
			Return(documents.Thread{}, errors.New("boom")).Once()
		m.db.ExpectRollback()

		res := call(t, h, "update_task", map[string]any{
			"task": taskID.String(), "completed": true, "comment": "Shipped",
		}, nil)
		require.True(t, res.IsError)
	})
}
