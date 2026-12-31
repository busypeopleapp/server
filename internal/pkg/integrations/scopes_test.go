package integrations_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/integrations"
)

func Test_Grants(t *testing.T) {
	held := []integrations.Scope{integrations.ScopeTasksWrite, integrations.ScopeChatsRead}
	for scope, want := range map[integrations.Scope]bool{
		integrations.ScopeTasksWrite:  true,
		integrations.ScopeTasksRead:   true, // write includes read
		integrations.ScopeChatsRead:   true,
		integrations.ScopeChatsWrite:  false, // read does not include write
		integrations.ScopePagesRead:   false,
		integrations.ScopeFilesWrite:  false,
		integrations.Scope("nothing"): false,
	} {
		assert.Equal(t, want, integrations.Grants(held, scope), scope)
	}
	assert.False(t, integrations.Grants(nil, integrations.ScopeTasksRead))
}

func Test_Scope(t *testing.T) {
	assert.True(t, integrations.ScopeFilesWrite.Known())
	assert.False(t, integrations.Scope("files:delete").Known())
	assert.Equal(t, integrations.ScopeFilesRead, integrations.ScopeFilesWrite.Read())
	assert.Equal(t, integrations.ScopeFilesRead, integrations.ScopeFilesRead.Read())
	assert.Len(t, integrations.Scopes, 11)
}

func Test_Event_Allowed(t *testing.T) {
	for name, tc := range map[string]struct {
		event integrations.Event
		held  []integrations.Scope
		want  bool
	}{
		"its read scope":           {integrations.EventTaskCreated, []integrations.Scope{integrations.ScopeTasksRead}, true},
		"its write scope":          {integrations.EventTaskCreated, []integrations.Scope{integrations.ScopeTasksWrite}, true},
		"another area":             {integrations.EventTaskCreated, []integrations.Scope{integrations.ScopeChatsWrite}, false},
		"a mention, any read":      {integrations.EventBotMentioned, []integrations.Scope{integrations.ScopePagesRead}, true},
		"a mention, any write":     {integrations.EventBotMentioned, []integrations.Scope{integrations.ScopeFilesWrite}, true},
		"a mention, no scope":      {integrations.EventBotMentioned, nil, false},
		"an installation event":    {integrations.EventInstallationDeleted, nil, true},
		"an unknown event":         {integrations.Event("x.y"), []integrations.Scope{integrations.ScopeTasksRead}, false},
		"a chat event, chats read": {integrations.EventChatMemberAdded, []integrations.Scope{integrations.ScopeChatsRead}, true},
		"a call event, calls read": {integrations.EventCallInvited, []integrations.Scope{integrations.ScopeCallsRead}, true},
		"a form event, chats read": {integrations.EventFormSubmitted, []integrations.Scope{integrations.ScopeChatsRead}, true},
		"a form event, tasks read": {integrations.EventFormOpened, []integrations.Scope{integrations.ScopeTasksRead}, false},
		"a call event, chats read": {integrations.EventCallInvited, []integrations.Scope{integrations.ScopeChatsRead}, false},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, tc.event.Allowed(tc.held))
		})
	}
}

func Test_Events(t *testing.T) {
	events := integrations.Events()
	assert.Len(t, events, 29)
	assert.True(t, slices.IsSorted(events))
	for _, e := range events {
		assert.True(t, e.Known(), e)
	}
	assert.False(t, integrations.Event("task.exploded").Known())
}
