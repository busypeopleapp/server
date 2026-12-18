package workspaces_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/pulse"
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_GetActivity(t *testing.T) {
	ws := testhelpers.GetTestWorkspace(t)
	me, task, project := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	ws.On("IsAdmin", mock.Anything, me).Return(true, nil).Maybe()
	since := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	r, m := getInstance(t)
	m.pulse.On("Feed", mock.Anything, pulse.FeedParams{
		Workspace: ws.ID(), Viewer: documents.Viewer{User: me, Admin: true}, Since: &since, Limit: 20,
	}).Return([]pulse.Event{
		{ID: types.NewIDV7Random(), Type: pulse.TaskCreated, Actor: &me, At: since.Add(time.Hour),
			Project: &pulse.Project{ID: project, Name: "Web", Slug: "web"},
			Target:  pulse.Target{Kind: pulse.TargetTask, ID: &task, Name: "Specs", Number: 7}},
		{ID: types.NewIDV7Random(), Type: pulse.MemberJoined, Actor: &me, At: since,
			Target: pulse.Target{Kind: pulse.TargetMember, ID: &me, Name: "me"}},
	}, int64(2), nil).Once()

	in := workspaces.GetActivityInput{Since: &since}
	in.WorkspaceID, in.Workspace, in.User = ws.ID(), ws, testhelpers.GetTestUser(t, me)
	require.Nil(t, in.UnmarshalHeaders(t.Context()))
	resp, err := r.HandleGetActivity(t.Context(), in)
	require.NoError(t, err)
	out, ok := resp.Response.(workspaces.ActivitiesOutput)
	require.True(t, ok)
	require.Len(t, out.List, 2)
	assert.Equal(t, "task.created", out.List[0].Type)
	assert.Equal(t, &workspaces.ActivityProjectOutput{ID: project, Name: "Web", Slug: "web"}, out.List[0].Project)
	assert.Equal(
		t,
		workspaces.ActivityTargetOutput{Kind: "task", ID: &task, Name: "Specs", Number: 7},
		out.List[0].Target,
	)
	assert.Nil(t, out.List[1].Project, "a member joining is outside projects")
}
