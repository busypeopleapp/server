package projects_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandlePutTaskClosed(t *testing.T) {
	wsID, pid, tid, uid := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	task := projectsPkg.Task{ID: tid, Project: pid, Name: "T"}

	makeInput := func(t *testing.T) (*projects.Resources, *mocks, projects.PutTaskClosedInput) {
		t.Helper()
		r, m := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)
		ws.On("IsAdmin", mock.Anything, uid).Return(true, nil).Maybe()
		m.projects.On("Get", mock.Anything, pid).Return(newProjectMock(t, pid, wsID), nil)
		m.projects.On("GetTask", mock.Anything, tid).Return(task, nil).Once()
		return r, m, projects.PutTaskClosedInput{
			ID: pid, TaskID: tid, WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, uid),
		}
	}
	byUser := mock.MatchedBy(func(a *types.IDV7) bool { return a != nil && *a == uid })

	t.Run("closes the task, which the output says closed", func(t *testing.T) {
		r, m, in := makeInput(t)
		in.Closed = true
		closed := task
		closed.Closed = true
		m.projects.On("SetTaskClosed", mock.Anything, tid, true, byUser).Return(closed, nil).Once()

		resp, err := r.HandlePutTaskClosed(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		body, err := json.Marshal(resp.Response)
		require.NoError(t, err)
		assert.Contains(t, string(body), `"closed":true`)
	})

	t.Run("with_sub_tasks closes the open sub-tasks too", func(t *testing.T) {
		r, m, in := makeInput(t)
		in.Closed, in.WithSubTasks = true, true
		m.projects.On("CloseTaskWithSubTasks", mock.Anything, tid, byUser).Return(task, nil).Once()

		resp, err := r.HandlePutTaskClosed(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("with_sub_tasks is ignored when reopening", func(t *testing.T) {
		r, m, in := makeInput(t)
		in.WithSubTasks = true
		m.projects.On("SetTaskClosed", mock.Anything, tid, false, byUser).Return(task, nil).Once()

		resp, err := r.HandlePutTaskClosed(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})
}
