package mcp_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/mcp"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// monday is the day of the test reminders.
var monday = time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC)

// chatIn is a chat with a visibility.
func chatIn(id types.IDV7, visibility repository.ChatVisibility) chats.ChatWithMember {
	return chats.ChatWithMember{ID: id, Name: "Launch", Visibility: visibility}
}

// writer returns a handler for one call of a caller who writes.
func writer(t *testing.T) (*mcp.Handler, *mocks) {
	t.Helper()
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	m.expectNicknames(false)
	return h, m
}

func Test_CreateReminder(t *testing.T) {
	ws := testhelpers.GetTestWorkspace(t).ID()
	id, chat, message := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("alone, for the user only", func(t *testing.T) {
		h, m := writer(t)
		due := time.Date(2027, 1, 4, 8, 30, 0, 0, time.UTC)
		m.documents.On("CreateReminder", mock.Anything, documents.CreateReminderParams{
			Workspace: ws, User: userID, CreatedBy: userID, Note: "Call Bob",
			Description: new("About\nthe launch"), Date: monday, Time: "09:30",
		}).Return(documents.Reminder{
			ID: id, User: userID, CreatedBy: types.NewNullIDV7FromIDV7(&userID), Note: "Call Bob",
			Description: "About\nthe launch", Date: monday, Time: "09:30", Source: documents.ReminderNote, DueAt: due,
		}, nil).Once()
		var out mcp.Reminder
		res := call(t, h, "create_reminder", map[string]any{
			"note": " Call Bob ", "description": "About\nthe launch", "date": "2027-01-04", "time": "09:30",
		}, &out)
		require.False(t, res.IsError, toolText(res))
		assert.Equal(t, mcp.Reminder{
			ID:          id.String(),
			Note:        "Call Bob",
			Description: "About\nthe launch",
			Source:      "note",
			Date:        "2027-01-04",
			Time:        "09:30",
			DueAt:       due,
		}, out)
		assert.Equal(t, &oauth.Target{Type: "reminder", ID: id.String()}, m.calls[0].Target,
			"the history has no note")
	})

	t.Run("nobody else can be reminded", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		w := post(h, "tools/call", map[string]any{"name": "create_reminder", "arguments": map[string]any{
			"note": "Call Bob", "date": "2027-01-04", "for": types.NewIDV7Random().String(),
		}})
		assert.Contains(t, w.Body.String(), "for")
		m.documents.AssertNotCalled(t, "CreateReminder", mock.Anything, mock.Anything)
	})

	for _, tt := range []struct {
		visibility repository.ChatVisibility
		private    bool
		name       string
	}{
		{repository.ChatVisibilityPublic, false, "Launch"},
		{repository.ChatVisibilityPrivate, true, ""},
	} {
		t.Run(fmt.Sprintf("about a message of a %s conversation", tt.visibility), func(t *testing.T) {
			h, m := writer(t)
			c := chatIn(chat, tt.visibility)
			m.chats.On("Quote", mock.Anything, ws, message, chats.Actor{User: userID}).
				Return(chats.Message{ID: message}, c, nil).Once()
			m.chats.On("RequireReader", mock.Anything, ws, chat, chats.Actor{User: userID}).Return(c, nil).Once()
			m.documents.On("CreateReminder", mock.Anything, mock.MatchedBy(func(p documents.CreateReminderParams) bool {
				return p.Private == tt.private && p.Chat.IDV7 == chat && p.Message.IDV7 == message
			})).Return(documents.Reminder{
				ID: id, Date: monday, Source: documents.ReminderChat, Chat: types.NewNullIDV7FromIDV7(&chat),
				ChatName: "Launch", Message: types.NewNullIDV7FromIDV7(&message),
			}, nil).Once()
			var out mcp.Reminder
			res := call(t, h, "create_reminder", map[string]any{
				"date": "2027-01-04", "channel": chat.String(), "message": message.String(),
			}, &out)
			require.False(t, res.IsError, toolText(res))
			assert.Equal(t, chat.String(), out.Channel)
			assert.Equal(t, message.String(), out.Message)
			assert.Equal(t, tt.name, out.ChannelName)
		})
	}

	t.Run("not from a conversation the user does not read", func(t *testing.T) {
		h, m := writer(t)
		m.chats.On("RequireReader", mock.Anything, ws, chat, mock.Anything).
			Return(chats.ChatWithMember{}, chats.ErrNoSuchChat).Once()
		res := call(t, h, "create_reminder", map[string]any{"date": "2027-01-04", "channel": chat.String()}, nil)
		assert.True(t, res.IsError)
		assert.Contains(t, toolText(res), "no such conversation")
	})

	t.Run("not about a message of another conversation", func(t *testing.T) {
		h, m := writer(t)
		m.chats.On("Quote", mock.Anything, ws, message, mock.Anything).
			Return(chats.Message{}, chatIn(types.NewIDV7Random(), repository.ChatVisibilityPublic), nil).Once()
		res := call(t, h, "create_reminder", map[string]any{
			"date": "2027-01-04", "channel": chat.String(), "message": message.String(),
		}, nil)
		assert.True(t, res.IsError)
		assert.Contains(t, toolText(res), "no such message")
	})

	for name, tt := range map[string]struct {
		args map[string]any
		text string
	}{
		"a date with a time": {map[string]any{"note": "a", "date": "2027-01-04T09:30:00Z"}, "date is not a day"},
		"a message alone":    {map[string]any{"date": "2027-01-04", "message": message.String()}, "needs its channel"},
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			h, _ := writer(t)
			res := call(t, h, "create_reminder", tt.args, nil)
			assert.True(t, res.IsError)
			assert.Contains(t, toolText(res), tt.text)
		})
	}

	for err, want := range map[error][2]string{
		documents.ErrNoteRequired:       {oauth.OutcomeError, "give a note"},
		documents.ErrPrivateNote:        {oauth.OutcomeError, "take no note"},
		documents.ErrInvalidReminder:    {oauth.OutcomeError, "HH:MM"},
		documents.ErrNoteTooLong:        {oauth.OutcomeError, "140 characters at most: keep a short title"},
		documents.ErrDescriptionTooLong: {oauth.OutcomeError, "4000 characters"},
		documents.ErrTooManyReminders:   {oauth.OutcomeDenied, "100 reminders"},
	} {
		t.Run(err.Error(), func(t *testing.T) {
			h, m := writer(t)
			m.documents.On("CreateReminder", mock.Anything, mock.Anything).Return(documents.Reminder{}, err).Once()
			res := call(t, h, "create_reminder", map[string]any{"date": "2027-01-04"}, nil)
			assert.True(t, res.IsError)
			assert.Contains(t, toolText(res), want[1])
			assert.Equal(t, want[0], m.calls[0].Outcome)
		})
	}
}

func Test_ListReminders(t *testing.T) {
	ws := testhelpers.GetTestWorkspace(t).ID()

	t.Run("in a state, private conversations unnamed", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead)
		m.expectToolCall()
		m.expectNicknames(false)
		open, private, page, bob := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		m.users.On("Get", mock.Anything, bob).Return(testUser(t), nil).Once()
		of := func(chat types.IDV7) documents.Reminder {
			return documents.Reminder{
				ID: types.NewIDV7Random(), Date: monday, Source: documents.ReminderChat,
				Chat: types.NewNullIDV7FromIDV7(&chat), ChatName: "Launch", CreatedBy: types.NewNullIDV7FromIDV7(&bob),
			}
		}
		m.documents.On("ListReminders", mock.Anything, documents.ListRemindersParams{
			Workspace: ws,
			Viewer:    documents.Viewer{User: userID},
			State:     documents.ReminderOverdue,
			Limit:     5,
			Offset:    10,
		}).Return([]documents.Reminder{of(open), of(open), of(private), {
			ID: types.NewIDV7Random(), Date: monday, Source: documents.ReminderTodo,
			Document: types.NewNullIDV7FromIDV7(&page), DocumentName: "Plan",
		}}, int64(14), nil).Once()
		m.documents.On("CommentTargets", mock.Anything, mock.Anything).
			Return(map[types.IDV7]documents.CommentTarget{}, nil).
			Once()
		m.projects.On("DescribedTasks", mock.Anything, mock.Anything).Return(map[types.IDV7]types.IDV7{}, nil).Once()
		// Each conversation is looked up once.
		m.chats.On("RequireReader", mock.Anything, ws, open, mock.Anything).
			Return(chatIn(open, repository.ChatVisibilityPublic), nil).Once()
		m.chats.On("RequireReader", mock.Anything, ws, private, mock.Anything).
			Return(chatIn(private, repository.ChatVisibilityPrivate), nil).Once()
		var out mcp.ListRemindersOutput
		res := call(t, h, "list_reminders", map[string]any{"state": "overdue", "limit": 5, "offset": 10}, &out)
		require.False(t, res.IsError, toolText(res))
		assert.Equal(t, int64(14), out.Total)
		require.Len(t, out.Reminders, 4)
		assert.Equal(t, "Launch", out.Reminders[1].ChannelName)
		require.NotNil(t, out.Reminders[1].SetBy)
		assert.Equal(t, bob.String(), out.Reminders[1].SetBy.ID)
		assert.Empty(t, out.Reminders[2].ChannelName)
		assert.Equal(t, "Plan", out.Reminders[3].DocumentName)
		assert.Nil(t, out.Reminders[3].SetBy)
	})

	t.Run("says where a comment or a description is", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead)
		m.expectToolCall()
		m.expectNicknames(false)
		task, plan, page := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		onTask, onPage, description := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		taskThread, pageThread := types.NewIDV7Random(), types.NewIDV7Random()
		of := func(document types.IDV7, name string) documents.Reminder {
			return documents.Reminder{
				ID: types.NewIDV7Random(), Date: monday, Source: documents.ReminderMention,
				Document: types.NewNullIDV7FromIDV7(&document), DocumentName: name,
			}
		}
		m.documents.On("ListReminders", mock.Anything, mock.Anything).Return([]documents.Reminder{
			of(onTask, ""), of(onTask, ""), of(onPage, ""), of(page, "Notes"), of(description, ""),
		}, int64(5), nil).Once()
		m.documents.On("CommentTargets", mock.Anything, []types.IDV7{onTask, onTask, onPage, page, description}).
			Return(map[types.IDV7]documents.CommentTarget{
				onTask: {Thread: taskThread, Task: types.NewNullIDV7FromIDV7(&task)},
				onPage: {Thread: pageThread, Document: types.NewNullIDV7FromIDV7(&plan)},
			}, nil).Once()
		m.projects.On("DescribedTasks", mock.Anything, []types.IDV7{onTask, onTask, onPage, page, description}).
			Return(map[types.IDV7]types.IDV7{description: task}, nil).Once()
		// Each task is looked up once.
		m.projects.On("VisibleTask", mock.Anything, mock.Anything, ws, task).
			Return(nil, projects.Task{ID: task, Number: 24, Name: "Ship it"}, nil).Once()
		m.documents.On("AccessDocument", mock.Anything, ws, documents.Viewer{User: userID}, plan, documents.LevelView).
			Return(documents.Document{ID: plan, Name: "Plan"}, documents.LevelView, nil).Once()
		var out mcp.ListRemindersOutput
		res := call(t, h, "list_reminders", map[string]any{}, &out)
		require.False(t, res.IsError, toolText(res))
		require.Len(t, out.Reminders, 5)
		for _, r := range out.Reminders[:2] {
			assert.Empty(t, r.Document, "the comment's body is no page")
			assert.Equal(t, task.String(), r.Task)
			assert.Equal(t, "#24", r.TaskNumber)
			assert.Equal(t, "Ship it", r.TaskName)
			assert.Equal(t, taskThread.String(), r.Thread)
		}
		assert.Equal(t, plan.String(), out.Reminders[2].Document)
		assert.Equal(t, "Plan", out.Reminders[2].DocumentName)
		assert.Equal(t, pageThread.String(), out.Reminders[2].Thread)
		assert.Equal(t, page.String(), out.Reminders[3].Document)
		assert.Equal(t, "Notes", out.Reminders[3].DocumentName)
		assert.Empty(t, out.Reminders[3].Thread)
		assert.Empty(t, out.Reminders[4].Document, "the description is no page")
		assert.Equal(t, "#24", out.Reminders[4].TaskNumber)
		assert.Empty(t, out.Reminders[4].Thread)
	})

	t.Run("refuses an unknown state", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead)
		m.expectToolCall()
		res := call(t, h, "list_reminders", map[string]any{"state": "late"}, nil)
		assert.True(t, res.IsError)
		assert.Contains(t, toolText(res), "state is")
	})
}

func Test_UpdateReminder(t *testing.T) {
	ws, id := testhelpers.GetTestWorkspace(t).ID(), types.NewIDV7Random()

	for field, method := range map[string]string{"done": "SetReminderDone", "disabled": "SetReminderDisabled"} {
		for _, value := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s %t", field, value), func(t *testing.T) {
				h, m := writer(t)
				m.documents.On(method, mock.Anything, ws, userID, id, value).
					Return(documents.Reminder{ID: id, Date: monday, Done: value}, nil).Once()
				var out mcp.Reminder
				res := call(t, h, "update_reminder", map[string]any{"reminder": id.String(), field: value}, &out)
				require.False(t, res.IsError, toolText(res))
				assert.Equal(t, value, out.Done)
			})
		}
	}

	for name, args := range map[string]map[string]any{
		"nothing":           {"reminder": id.String()},
		"both":              {"reminder": id.String(), "done": true, "disabled": true},
		"a change and done": {"reminder": id.String(), "done": true, "note": "a"},
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			h, _ := writer(t)
			res := call(t, h, "update_reminder", args, nil)
			assert.True(t, res.IsError)
			assert.Contains(t, toolText(res), "one at a time")
		})
	}

	for err, text := range map[error]string{
		documents.ErrNoSuchReminder: "no such reminder",
		documents.ErrTodoReminder:   "to-do",
		documents.ErrReminderSent:   "already sent",
	} {
		t.Run(err.Error(), func(t *testing.T) {
			h, m := writer(t)
			m.documents.On("SetReminderDone", mock.Anything, ws, userID, id, true).
				Return(documents.Reminder{}, err).Once()
			res := call(t, h, "update_reminder", map[string]any{"reminder": id.String(), "done": true}, nil)
			assert.True(t, res.IsError)
			assert.Contains(t, toolText(res), text)
		})
	}
}

func Test_UpdateReminder_Edit(t *testing.T) {
	ws, id := testhelpers.GetTestWorkspace(t).ID(), types.NewIDV7Random()

	t.Run("only what is given", func(t *testing.T) {
		h, m := writer(t)
		m.documents.On("UpdateReminder", mock.Anything, documents.UpdateReminderParams{
			Workspace: ws, User: userID, ID: id, Description: new(""), Date: &monday, Time: new("10:00"),
		}).Return(documents.Reminder{ID: id, Note: "Call Bob", Date: monday, Time: "10:00"}, nil).Once()
		var out mcp.Reminder
		res := call(t, h, "update_reminder", map[string]any{
			"reminder": id.String(), "description": "", "date": "2027-01-04", "time": " 10:00 ",
		}, &out)
		require.False(t, res.IsError, toolText(res))
		assert.Equal(t, "10:00", out.Time)
	})

	t.Run("refuses a bad date", func(t *testing.T) {
		h, _ := writer(t)
		res := call(t, h, "update_reminder", map[string]any{"reminder": id.String(), "date": "tomorrow"}, nil)
		assert.True(t, res.IsError)
		assert.Contains(t, toolText(res), "date is not a day")
	})

	t.Run("refuses one of a page", func(t *testing.T) {
		h, m := writer(t)
		m.documents.On("UpdateReminder", mock.Anything, mock.Anything).
			Return(documents.Reminder{}, documents.ErrReminderNotEditable).Once()
		res := call(t, h, "update_reminder", map[string]any{"reminder": id.String(), "note": "a"}, nil)
		assert.True(t, res.IsError)
		assert.Contains(t, toolText(res), "set for themselves")
	})
}

func Test_GetReminder(t *testing.T) {
	ws, id, page := testhelpers.GetTestWorkspace(t).ID(), types.NewIDV7Random(), types.NewIDV7Random()
	long := strings.TrimSpace(strings.Repeat("word ", 200))
	r := documents.Reminder{
		ID: id, User: userID, Date: monday, Note: "Call Bob", Description: long, Source: documents.ReminderNote,
		Document: types.NewNullIDV7FromIDV7(&page), DocumentName: "Plan",
	}
	reader := func(t *testing.T) (*mcp.Handler, *mocks) {
		t.Helper()
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead)
		m.expectToolCall()
		m.expectNicknames(false)
		return h, m
	}

	t.Run("whole, with its page", func(t *testing.T) {
		h, m := reader(t)
		m.documents.On("GetReminder", mock.Anything, ws, documents.Viewer{User: userID}, id).Return(r, nil).Once()
		m.documents.On("CommentTargets", mock.Anything, mock.Anything).
			Return(map[types.IDV7]documents.CommentTarget{}, nil).
			Once()
		m.projects.On("DescribedTasks", mock.Anything, mock.Anything).Return(map[types.IDV7]types.IDV7{}, nil).Once()
		var out mcp.Reminder
		res := call(t, h, "get_reminder", map[string]any{"reminder": id.String()}, &out)
		require.False(t, res.IsError, toolText(res))
		assert.Equal(t, long, out.Description)
		assert.False(t, out.DescriptionCut)
		assert.Equal(t, page.String(), out.Document)
		assert.Nil(t, out.For)
	})

	for name, target := range map[string]documents.CommentTarget{
		"task": {Thread: types.NewIDV7Random(), Task: types.NewNullIDV7FromIDV7(&page)},
		"page": {Thread: types.NewIDV7Random(), Document: types.NewNullIDV7FromIDV7(&page)},
	} {
		t.Run("from a comment on a "+name+" the user does not see", func(t *testing.T) {
			h, m := reader(t)
			m.documents.On("GetReminder", mock.Anything, ws, mock.Anything, id).Return(r, nil).Once()
			m.documents.On("CommentTargets", mock.Anything, []types.IDV7{page}).
				Return(map[types.IDV7]documents.CommentTarget{page: target}, nil).Once()
			m.projects.On("DescribedTasks", mock.Anything, mock.Anything).Return(nil, nil).Once()
			if name == "task" {
				m.projects.On("VisibleTask", mock.Anything, mock.Anything, ws, page).
					Return(nil, projects.Task{}, projects.ErrNoSuchTask).Once()
			} else {
				m.documents.On("AccessDocument", mock.Anything, ws, mock.Anything, page, documents.LevelView).
					Return(documents.Document{}, documents.LevelNone, documents.ErrForbidden).Once()
			}
			var out mcp.Reminder
			res := call(t, h, "get_reminder", map[string]any{"reminder": id.String()}, &out)
			require.False(t, res.IsError, toolText(res))
			assert.Empty(t, out.Document)
			assert.Empty(t, out.DocumentName)
			assert.Empty(t, out.Task)
			assert.Empty(t, out.Thread)
		})
	}

	t.Run("from the description of a task the user does not see", func(t *testing.T) {
		h, m := reader(t)
		task := types.NewIDV7Random()
		m.documents.On("GetReminder", mock.Anything, ws, mock.Anything, id).Return(r, nil).Once()
		m.documents.On("CommentTargets", mock.Anything, mock.Anything).Return(nil, nil).Once()
		m.projects.On("DescribedTasks", mock.Anything, []types.IDV7{page}).
			Return(map[types.IDV7]types.IDV7{page: task}, nil).Once()
		m.projects.On("VisibleTask", mock.Anything, mock.Anything, ws, task).
			Return(nil, projects.Task{}, projects.ErrNoSuchTask).Once()
		var out mcp.Reminder
		res := call(t, h, "get_reminder", map[string]any{"reminder": id.String()}, &out)
		require.False(t, res.IsError, toolText(res))
		assert.Empty(t, out.Document)
		assert.Empty(t, out.Task)
	})

	t.Run("whole even when where its comment is cannot be read", func(t *testing.T) {
		h, m := reader(t)
		m.documents.On("GetReminder", mock.Anything, ws, mock.Anything, id).Return(r, nil).Once()
		m.documents.On("CommentTargets", mock.Anything, mock.Anything).Return(nil, assert.AnError).Once()
		m.projects.On("DescribedTasks", mock.Anything, mock.Anything).Return(nil, assert.AnError).Once()
		var out mcp.Reminder
		res := call(t, h, "get_reminder", map[string]any{"reminder": id.String()}, &out)
		require.False(t, res.IsError, toolText(res))
		assert.Equal(t, long, out.Description)
	})

	t.Run("set for another member", func(t *testing.T) {
		h, m := reader(t)
		bob, theirs := types.NewIDV7Random(), r
		theirs.User = bob
		m.users.On("Get", mock.Anything, bob).Return(testUser(t), nil).Once()
		m.documents.On("GetReminder", mock.Anything, ws, mock.Anything, id).Return(theirs, nil).Once()
		m.documents.On("CommentTargets", mock.Anything, mock.Anything).
			Return(map[types.IDV7]documents.CommentTarget{}, nil).
			Once()
		m.projects.On("DescribedTasks", mock.Anything, mock.Anything).Return(map[types.IDV7]types.IDV7{}, nil).Once()
		var out mcp.Reminder
		res := call(t, h, "get_reminder", map[string]any{"reminder": id.String()}, &out)
		require.False(t, res.IsError, toolText(res))
		require.NotNil(t, out.For)
		assert.Equal(t, bob.String(), out.For.ID)
	})

	t.Run("a list has its start", func(t *testing.T) {
		h, m := reader(t)
		m.documents.On("ListReminders", mock.Anything, mock.Anything).
			Return([]documents.Reminder{r}, int64(1), nil).Once()
		m.documents.On("CommentTargets", mock.Anything, mock.Anything).
			Return(map[types.IDV7]documents.CommentTarget{}, nil).
			Once()
		m.projects.On("DescribedTasks", mock.Anything, mock.Anything).Return(map[types.IDV7]types.IDV7{}, nil).Once()
		var out mcp.ListRemindersOutput
		res := call(t, h, "list_reminders", map[string]any{}, &out)
		require.False(t, res.IsError, toolText(res))
		require.Len(t, out.Reminders, 1)
		assert.True(t, out.Reminders[0].DescriptionCut)
		assert.Less(t, len(out.Reminders[0].Description), 310)
	})
}

func Test_ServerInstructions_Planning(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	w := post(h, "initialize", map[string]any{
		"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "test", "version": "1"},
	})
	var resp rpc
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp), w.Body.String())
	var out struct {
		Instructions string `json:"instructions"`
	}
	require.NoError(t, json.Unmarshal(resp.Result, &out))
	assert.Contains(t, out.Instructions, mcp.PlanningGuide)
	assert.Contains(t, out.Instructions, mcp.MarkdownGuide)
}
