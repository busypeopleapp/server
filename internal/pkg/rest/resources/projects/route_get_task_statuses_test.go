package projects_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/projects"
	"busypeople.tech/server/internal/pkg/rest/statusesrest"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_HandleGetTaskStatuses(t *testing.T) {
	wsID := types.NewIDV7Random()
	pid := types.NewIDV7Random()

	t.Run("happy path returns ordered statuses", func(t *testing.T) {
		r, m := getInstance(t)

		p := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()

		now := time.Now().UTC()
		idA := types.NewIDV7Random()
		idB := types.NewIDV7Random()
		statuses := []projectsPkg.TaskStatus{
			{ID: idA, Project: pid, Name: "Open", FromTodo: true, CreatedAt: now, UpdatedAt: now},
			{ID: idB, Project: pid, Name: "Done", AfterStatuses: []types.IDV7{idA}, CreatedAt: now, UpdatedAt: now},
		}
		m.projects.On("ListTaskStatuses", mock.Anything, pid).
			Return(statuses, nil).Once()

		in := projects.GetTaskStatusesInput{ID: pid,
			WorkspaceID: wsID}

		resp, err := r.HandleGetTaskStatuses(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(statusesrest.TaskStatusesOutput)
		require.True(t, ok)
		require.Len(t, out.List, 2)
		assert.Equal(t, "Open", out.List[0].Name)
		assert.True(t, out.List[0].FromTodo)
		assert.Equal(t, []types.IDV7{}, out.List[0].AfterStatuses, "no predecessors: an empty list, never null")
		raw, err := json.Marshal(out.List[0])
		require.NoError(t, err)
		assert.Contains(t, string(raw), `"after_statuses":[]`)
		assert.Equal(t, []types.IDV7{idA}, out.List[1].AfterStatuses)
	})

	t.Run("project not found returns 404", func(t *testing.T) {
		r, m := getInstance(t)
		m.projects.On("Get", mock.Anything, pid).
			Return(nil, projectsPkg.ErrNoSuchProject).Once()

		in := projects.GetTaskStatusesInput{ID: pid,
			WorkspaceID: wsID}

		_, err := r.HandleGetTaskStatuses(t.Context(), in)
		require.Error(t, err)
	})
}
