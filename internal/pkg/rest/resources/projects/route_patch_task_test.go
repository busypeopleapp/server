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
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_PatchTaskInput_JSON(t *testing.T) {
	t.Run("null clears, absent leaves unchanged, value sets", func(t *testing.T) {
		assignee := types.NewIDV7Random()
		var in projects.PatchTaskInput
		// Same decoding as the generated input parser; the embedded auth
		// struct carries no json tags by design.
		//nolint:musttag // see above
		require.NoError(t, json.Unmarshal(
			[]byte(`{"status": null, "assignee": "`+assignee.String()+`"}`), &in))

		assert.True(t, in.Status.Clear())
		require.NotNil(t, in.Assignee.Value)
		assert.Equal(t, assignee, *in.Assignee.Value)
		assert.False(t, in.DueDate.Set)
	})
}

func Test_Resource_HandlePatchTask(t *testing.T) {
	wsID := types.NewIDV7Random()
	pid := types.NewIDV7Random()
	tid := types.NewIDV7Random()
	uid := types.NewIDV7Random()

	makeInput := func(t *testing.T) (*projects.Resources, *mocks, projects.PatchTaskInput) {
		t.Helper()
		r, m := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)
		ws.On("IsAdmin", mock.Anything, uid).Return(true, nil).Maybe()

		p := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil)
		m.projects.On("GetTask", mock.Anything, tid).
			Return(projectsPkg.Task{ID: tid, Project: pid, Name: "T"}, nil).Once()

		return r, m, projects.PatchTaskInput{
			ID:          pid,
			TaskID:      tid,
			WorkspaceID: wsID,
			Workspace:   ws,
			User:        testhelpers.GetTestUser(t, uid),
		}
	}

	t.Run("null status, assignee and due date are forwarded as clears", func(t *testing.T) {
		r, m, in := makeInput(t)
		in.Status = types.Patch[types.IDV7]{Set: true}
		in.Assignee = types.Patch[types.IDV7]{Set: true}
		in.DueDate = types.Patch[time.Time]{Set: true}

		m.projects.On("UpdateTask", mock.Anything, tid,
			mock.MatchedBy(func(p projectsPkg.UpdateTaskParams) bool {
				return p.Status.Clear() && p.Assignee.Clear() && p.DueDate.Clear() &&
					p.Actor != nil && *p.Actor == uid
			}),
			mock.Anything,
		).Return(projectsPkg.Task{ID: tid, Project: pid, Name: "T"}, nil).Once()

		resp, err := r.HandlePatchTask(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("omitted fields are forwarded as unchanged", func(t *testing.T) {
		r, m, in := makeInput(t)
		name := "Renamed"
		in.Name = &name

		m.projects.On("UpdateTask", mock.Anything, tid,
			mock.MatchedBy(func(p projectsPkg.UpdateTaskParams) bool {
				return p.Name != nil && *p.Name == name &&
					!p.Status.Set && !p.Assignee.Set && !p.DueDate.Set
			}),
			mock.Anything,
		).Return(projectsPkg.Task{ID: tid, Project: pid, Name: name}, nil).Once()

		_, err := r.HandlePatchTask(t.Context(), in)
		require.NoError(t, err)
	})
}
