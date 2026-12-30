package documents_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest/resources/documents"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_Resolve_IntegrationScopes(t *testing.T) {
	ws := testhelpers.GetTestWorkspace(t)
	bot := types.NewIDV7Random()
	asMember(ws, bot)
	r, m := getInstance(t)
	ctx := integrations.WithAccess(t.Context(), integrations.Access{
		Integration: types.NewIDV7Random(), Workspace: ws.ID(), Bot: bot,
		Scopes: []integrations.Scope{integrations.ScopePagesRead},
	})
	ctx = route.WithScopeContext(ctx, "pages:read")
	msg, event, task, project := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random()
	comment := types.NewIDV7Random()

	in := documents.ResolveInput{WorkspaceID: ws.ID(), Workspace: ws, References: []documents.ReferenceInput{
		{Kind: "message", ID: msg}, {Kind: "event", ID: event}, {Kind: "task", ID: task},
		{Kind: "project", ID: project}, {Kind: "document", ID: comment},
	}}
	in.Session.User = bot
	m.documents.On("Get", mock.Anything, comment).
		Return(docsModule.Document{ID: comment, Workspace: ws.ID(), Profile: docsModule.ProfileComment}, nil).Once()
	m.documents.On("DocumentLevels", mock.Anything, ws.ID(), docsModule.Viewer{User: bot}, mock.Anything).
		Return(map[types.IDV7]docsModule.Level{comment: docsModule.LevelView}, nil).Once()
	m.documents.On("CommentTargets", mock.Anything, []types.IDV7{comment}).
		Return(map[types.IDV7]docsModule.CommentTarget{
			comment: {Thread: types.NewIDV7Random(), Task: types.NewNullIDV7FromIDV7(&task)},
		}, nil).Once()
	// Nothing is read of the others: the token holds none of their scopes.
	resp, err := r.HandleResolve(ctx, in)
	require.NoError(t, err)
	out, ok := resp.Response.(documents.ResolveOutput)
	require.True(t, ok)
	assert.Equal(t, documents.ResolvedMessage{Restricted: true}, out.Messages[msg.String()])
	assert.Equal(t, documents.ResolvedEvent{Restricted: true}, out.Events[event.String()])
	assert.Equal(t, documents.ResolvedTask{Restricted: true}, out.Tasks[task.String()])
	assert.Equal(t, documents.ResolvedProject{Restricted: true}, out.Projects[project.String()])
	assert.Equal(t, documents.ResolvedDocument{Profile: "comment", Access: "view"}, out.Documents[comment.String()],
		"the task of a comment is left out")
}
