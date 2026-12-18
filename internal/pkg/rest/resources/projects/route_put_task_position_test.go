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
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_PutTaskPositionInput_JSON(t *testing.T) {
	t.Run("status null moves to todo, after sets the anchor", func(t *testing.T) {
		after := types.NewIDV7Random()
		var in projects.PutTaskPositionInput
		// Same decoding as the generated input parser; the embedded auth
		// struct carries no json tags by design.
		//nolint:musttag // see above
		require.NoError(t, json.Unmarshal([]byte(`{"status": null, "after": "`+after.String()+`"}`), &in))
		assert.True(t, in.Status.Clear())
		assert.True(t, in.After.Valid)
		assert.Equal(t, after, in.After.IDV7)
	})

	t.Run("empty body keeps the status and moves first", func(t *testing.T) {
		var in projects.PutTaskPositionInput
		//nolint:musttag // see above
		require.NoError(t, json.Unmarshal([]byte(`{}`), &in))
		assert.False(t, in.Status.Set)
		assert.False(t, in.After.Valid)
	})
}

func Test_Resource_HandlePutTaskPosition(t *testing.T) {
	wsID := types.NewIDV7Random()
	pid := types.NewIDV7Random()
	tid := types.NewIDV7Random()
	uid := types.NewIDV7Random()

	makeInput := func(t *testing.T) (*projects.Resources, *mocks, projects.PutTaskPositionInput) {
		t.Helper()
		r, m := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)
		ws.On("IsAdmin", mock.Anything, uid).Return(true, nil).Maybe()

		p := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil)
		m.projects.On("GetTask", mock.Anything, tid).
			Return(projectsPkg.Task{ID: tid, Project: pid, Name: "T"}, nil).Once()

		return r, m, projects.PutTaskPositionInput{
			ID:          pid,
			TaskID:      tid,
			WorkspaceID: wsID,
			Workspace:   ws,
			User:        testhelpers.GetTestUser(t, uid),
		}
	}

	t.Run("forwards status, anchor and actor and returns the moved task", func(t *testing.T) {
		r, m, in := makeInput(t)
		statusID := types.NewIDV7Random()
		after := types.NewIDV7Random()
		in.Status = types.Patch[types.IDV7]{Set: true, Value: &statusID}
		in.After = types.NewNullIDV7FromIDV7(&after)
		in.Reopen = true

		m.projects.On("MoveTask", mock.Anything,
			mock.MatchedBy(func(p projectsPkg.MoveTaskParams) bool {
				return p.Task == tid && p.Reopen &&
					p.Status.Value != nil && *p.Status.Value == statusID &&
					p.After != nil && *p.After == after &&
					p.Actor != nil && *p.Actor == uid
			}),
			mock.Anything,
		).Return(projectsPkg.Task{ID: tid, Project: pid, Name: "T", Position: 3}, nil).Once()

		resp, err := r.HandlePutTaskPosition(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		out, ok := resp.Response.(projects.TaskOutput)
		require.True(t, ok)
		assert.Equal(t, uint32(3), out.Position)
	})

	t.Run("no anchor is forwarded as nil", func(t *testing.T) {
		r, m, in := makeInput(t)

		m.projects.On("MoveTask", mock.Anything,
			mock.MatchedBy(func(p projectsPkg.MoveTaskParams) bool {
				return p.After == nil && !p.Status.Set
			}),
			mock.Anything,
		).Return(projectsPkg.Task{ID: tid, Project: pid, Name: "T"}, nil).Once()

		_, err := r.HandlePutTaskPosition(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("forwards a new parent", func(t *testing.T) {
		r, m, in := makeInput(t)
		parent := types.NewIDV7Random()
		in.ParentTask = types.Patch[types.IDV7]{Set: true, Value: &parent}

		m.projects.On("MoveTask", mock.Anything,
			mock.MatchedBy(func(p projectsPkg.MoveTaskParams) bool {
				return p.Parent.Set && p.Parent.Value != nil && *p.Parent.Value == parent
			}),
			mock.Anything,
		).Return(projectsPkg.Task{ID: tid, Project: pid, Name: "T", ParentTask: types.NewNullIDV7FromIDV7(&parent)}, nil).
			Once()
		_, err := r.HandlePutTaskPosition(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("forwards a null parent", func(t *testing.T) {
		r, m, in := makeInput(t)
		in.ParentTask = types.Patch[types.IDV7]{Set: true}
		m.projects.On("MoveTask", mock.Anything,
			mock.MatchedBy(func(p projectsPkg.MoveTaskParams) bool { return p.Parent.Set && p.Parent.Value == nil }),
			mock.Anything,
		).Return(projectsPkg.Task{ID: tid, Project: pid, Name: "T"}, nil).Once()
		_, err := r.HandlePutTaskPosition(t.Context(), in)
		require.NoError(t, err)
	})

	for _, tc := range []struct {
		name   string
		err    error
		status resterrors.ErrorType
	}{
		{"invalid anchor is 422", projectsPkg.ErrInvalidTaskAnchor, resterrors.InvalidRequest},
		{"a sub-task as parent is 422", projectsPkg.ErrSubTaskNesting, resterrors.InvalidRequest},
		{"a task with sub-tasks under a parent is 422", projectsPkg.ErrTaskHasSubTasks, resterrors.InvalidRequest},
		{"the task as its own parent is 422", projectsPkg.ErrTaskOwnParent, resterrors.InvalidRequest},
		{"an archived parent is 422", projectsPkg.ErrParentArchived, resterrors.InvalidRequest},
		{"unknown status is 404", projectsPkg.ErrNoSuchTaskStatus, resterrors.NotFound},
		{"task gone is 404", projectsPkg.ErrNoSuchTask, resterrors.NotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, m, in := makeInput(t)
			m.projects.On("MoveTask", mock.Anything, mock.Anything, mock.Anything).
				Return(projectsPkg.Task{}, tc.err).Once()

			_, err := r.HandlePutTaskPosition(t.Context(), in)
			var restErr *resterrors.Error
			require.ErrorAs(t, err, &restErr)
			assert.Equal(t, tc.status, restErr.Type)
		})
	}
}
