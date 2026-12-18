package documents_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
	r, _ := getInstance(t)
	ctx := integrations.WithAccess(t.Context(), integrations.Access{
		Integration: types.NewIDV7Random(), Workspace: ws.ID(), Bot: bot,
		Scopes: []integrations.Scope{integrations.ScopePagesRead},
	})
	ctx = route.WithScopeContext(ctx, "pages:read")
	msg, event, task, project := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random()

	in := documents.ResolveInput{WorkspaceID: ws.ID(), Workspace: ws, References: []documents.ReferenceInput{
		{Kind: "message", ID: msg}, {Kind: "event", ID: event}, {Kind: "task", ID: task},
		{Kind: "project", ID: project},
	}}
	in.Session.User = bot
	// Nothing is read: the token holds none of their scopes.
	resp, err := r.HandleResolve(ctx, in)
	require.NoError(t, err)
	out, ok := resp.Response.(documents.ResolveOutput)
	require.True(t, ok)
	assert.Equal(t, documents.ResolvedMessage{Restricted: true}, out.Messages[msg.String()])
	assert.Equal(t, documents.ResolvedEvent{Restricted: true}, out.Events[event.String()])
	assert.Equal(t, documents.ResolvedTask{Restricted: true}, out.Tasks[task.String()])
	assert.Equal(t, documents.ResolvedProject{Restricted: true}, out.Projects[project.String()])
}
