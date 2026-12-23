package projects_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/projects"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/statusesrest"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandlePatchTaskStatus(t *testing.T) {
	wsID, pid, sid, uid := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	in := projects.PatchTaskStatusInput{ID: pid, StatusID: sid}
	in.WorkspaceID, in.User = wsID, testhelpers.GetTestUser(t, uid)
	ws := testhelpers.GetTestWorkspace(t)
	ws.On("IsAdmin", mock.Anything, uid).Return(false, nil).Maybe()
	in.Workspace = ws
	in.Completes = new(true)

	t.Run("a project admin makes a status complete its tasks, and learns how many stay open", func(t *testing.T) {
		r, m := getInstance(t)
		p := newProjectMock(t, pid, wsID)
		p.On("IsAdmin", mock.Anything, uid).Return(true, nil).Once()
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()
		m.projects.On("OwnTaskStatus", mock.Anything, pid, sid).
			Return(projectsPkg.TaskStatus{ID: sid, Project: pid}, nil).Once()
		m.projects.On("UpdateTaskStatus", mock.Anything, sid,
			projectsPkg.UpdateTaskStatusParams{Completes: new(true)}).
			Return(projectsPkg.TaskStatus{ID: sid, Project: pid, Completes: true, OpenTasks: new(int64(4))}, nil).Once()

		resp, err := r.HandlePatchTaskStatus(t.Context(), in)
		require.NoError(t, err)
		out := resp.Response.(statusesrest.TaskStatusOutput)
		assert.True(t, out.Completes)
		assert.Equal(t, new(int64(4)), out.OpenTasks)
	})

	t.Run("a member who is not an admin may not", func(t *testing.T) {
		r, m := getInstance(t)
		p := newProjectMock(t, pid, wsID)
		p.On("IsAdmin", mock.Anything, uid).Return(false, nil).Once()
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()

		_, err := r.HandlePatchTaskStatus(t.Context(), in)
		requireRestError(t, err, resterrors.Forbidden)
	})
}
