package projects_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/projects"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandlePatchTasksBatch(t *testing.T) {
	wsID := types.NewIDV7Random()
	pid := types.NewIDV7Random()
	callerID := types.NewIDV7Random()

	// makeInput builds the auth-passing skeleton: workspace admin
	// short-circuits the requireProjectMembershipOrWorkspaceAdmin
	// gate (no project mock IsMember/IsAdmin needed) and the project
	// is attached to the workspace.
	makeInput := func(t *testing.T) (*projects.Resources, *mocks, projects.PatchTasksBatchInput) {
		t.Helper()
		r, m := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)
		ws.On("ID").Return(wsID).Maybe()
		ws.On("IsAdmin", mock.Anything, callerID).Return(true, nil).Maybe()

		p := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()

		in := projects.PatchTasksBatchInput{ID: pid,
			WorkspaceID: wsID,
			Workspace:   ws,
			User:        testhelpers.GetTestUser(t, callerID)}
		return r, m, in
	}

	t.Run("happy path forwards params and returns updated tasks", func(t *testing.T) {
		r, m, in := makeInput(t)
		t1, t2 := types.NewIDV7Random(), types.NewIDV7Random()
		assignee := types.NewIDV7Random()
		due := time.Now().Add(48 * time.Hour).UTC()
		in.TaskIDs = []types.IDV7{t1, t2}
		in.Assignee = types.Patch[types.IDV7]{Set: true, Value: &assignee}
		in.DueDate = types.Patch[time.Time]{Set: true, Value: &due}

		var got projectsPkg.BulkUpdateTasksParams
		m.projects.On("BulkUpdateTasks", mock.Anything,
			mock.MatchedBy(func(p projectsPkg.BulkUpdateTasksParams) bool {
				got = p
				return p.Project == pid
			}),
		).Return([]projectsPkg.Task{
			{ID: t1, Project: pid, Name: "A"},
			{ID: t2, Project: pid, Name: "B"},
		}, nil).Once()

		resp, err := r.HandlePatchTasksBatch(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(projects.TasksOutput)
		require.True(t, ok)
		require.Len(t, out.List, 2)

		// Forwarded params: ids verbatim, Assignee / DueDate patches as sent.
		assert.Equal(t, []types.IDV7{t1, t2}, got.TaskIDs)
		require.NotNil(t, got.Assignee.Value)
		assert.Equal(t, assignee, *got.Assignee.Value)
		require.NotNil(t, got.DueDate.Value)
		assert.Equal(t, due, *got.DueDate.Value)
		assert.Nil(t, got.Completed)
		assert.Nil(t, got.Archived)
	})

	t.Run("null assignee and due date are forwarded as clears", func(t *testing.T) {
		r, m, in := makeInput(t)
		t1 := types.NewIDV7Random()
		in.TaskIDs = []types.IDV7{t1}
		in.Assignee = types.Patch[types.IDV7]{Set: true}
		in.DueDate = types.Patch[time.Time]{Set: true}

		m.projects.On("BulkUpdateTasks", mock.Anything,
			mock.MatchedBy(func(p projectsPkg.BulkUpdateTasksParams) bool {
				return p.Assignee.Clear() && p.DueDate.Clear()
			}),
		).Return([]projectsPkg.Task{{ID: t1, Project: pid, Name: "A"}}, nil).Once()

		_, err := r.HandlePatchTasksBatch(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("Completed/Archived tri-states are forwarded as pointers", func(t *testing.T) {
		// Bulk-completing without changing assignee/due_date is the
		// "mark these N tasks done" UX. The handler must forward
		// the `*bool` even when assignee/due_date are absent.
		r, m, in := makeInput(t)
		t1 := types.NewIDV7Random()
		yes := true
		in.TaskIDs = []types.IDV7{t1}
		in.Completed = &yes
		in.Archived = &yes

		var got projectsPkg.BulkUpdateTasksParams
		m.projects.On("BulkUpdateTasks", mock.Anything,
			mock.MatchedBy(func(p projectsPkg.BulkUpdateTasksParams) bool {
				got = p
				return true
			}),
		).Return([]projectsPkg.Task{{ID: t1, Project: pid}}, nil).Once()

		_, err := r.HandlePatchTasksBatch(t.Context(), in)
		require.NoError(t, err)
		require.NotNil(t, got.Completed)
		assert.True(t, *got.Completed)
		require.NotNil(t, got.Archived)
		assert.True(t, *got.Archived)
	})

	t.Run("no mutable field bubbles 422", func(t *testing.T) {
		r, m, in := makeInput(t)
		in.TaskIDs = []types.IDV7{types.NewIDV7Random()}
		m.projects.On("BulkUpdateTasks", mock.Anything, mock.Anything).
			Return(nil, projectsPkg.ErrNoTaskUpdates).Once()

		_, err := r.HandlePatchTasksBatch(t.Context(), in)
		require.Error(t, err)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})

	t.Run("missing ids bubble as 404 listing the offending ids", func(t *testing.T) {
		r, m, in := makeInput(t)
		t1, t2 := types.NewIDV7Random(), types.NewIDV7Random()
		yes := true
		in.TaskIDs = []types.IDV7{t1, t2}
		in.Completed = &yes
		m.projects.On("BulkUpdateTasks", mock.Anything, mock.Anything).
			Return(nil, projectsPkg.TasksNotFoundError{Missing: []types.IDV7{t2}}).Once()

		_, err := r.HandlePatchTasksBatch(t.Context(), in)
		require.Error(t, err)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
		// `Error()` returns only the static type label — the missing
		// id lives in `Details`, which the JSON renderer surfaces to
		// clients so they can fix their input.
		require.NotEmpty(t, restErr.Details)
		assert.Contains(t, restErr.Details[0], t2.String())
	})
}
