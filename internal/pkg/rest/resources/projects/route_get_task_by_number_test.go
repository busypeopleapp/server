package projects_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/authctx"
	docsModule "busypeople.tech/server/internal/pkg/documents"
	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resources/projects"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
)

func Test_Resource_HandleGetTaskByNumber(t *testing.T) {
	wsID, pid, tid := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("returns the task with its number and project", func(t *testing.T) {
		r, m := getInstance(t)
		m.projects.On("GetTaskByNumber", mock.Anything, wsID, int64(42), mock.Anything).
			Return(projectsPkg.Task{ID: tid, Number: 42, Project: pid, Name: "T"}, nil).Once()
		m.projects.On("Get", mock.Anything, pid).Return(newProjectMock(t, pid, wsID), nil).Once()

		resp, err := r.HandleGetTaskByNumber(t.Context(), projects.GetTaskByNumberInput{Number: 42, WorkspaceID: wsID})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		out, ok := resp.Response.(projects.TaskOutput)
		require.True(t, ok)
		assert.Equal(t, uint64(42), out.Number)
		assert.Equal(t, pid, out.Project)
	})

	t.Run("a sub-task names its parent with its counts, zero ones included", func(t *testing.T) {
		r, m := getInstance(t)
		parent := types.NewIDV7Random()
		sub := projectsPkg.Task{
			ID:         tid,
			Number:     42,
			Project:    pid,
			Name:       "T",
			ParentTask: types.NewNullIDV7FromIDV7(&parent),
		}
		m.projects.ExpectedCalls = nil
		m.projects.On("GetTaskByNumber", mock.Anything, wsID, int64(42), mock.Anything).Return(sub, nil).Once()
		m.projects.On("Get", mock.Anything, pid).Return(newProjectMock(t, pid, wsID), nil).Once()
		m.projects.On("TaskFamily", mock.Anything, sub).Return(sub, &projectsPkg.TaskParent{
			ID: parent, Number: 120, Name: "Ship release 0.4", SubTasksCount: 3,
		}, nil).Once()

		resp, err := r.HandleGetTaskByNumber(t.Context(), projects.GetTaskByNumberInput{Number: 42, WorkspaceID: wsID})
		require.NoError(t, err)
		out, ok := resp.Response.(projects.TaskOutput)
		require.True(t, ok)
		assert.Equal(t, &projects.TaskParentOutput{
			ID: parent, Number: 120, Name: "Ship release 0.4", SubTasksCount: 3,
		}, out.Parent)
		require.NoError(t, rest.Validator.Struct(out), "the router validates outputs: a zero count is valid")
	})

	t.Run("a parent's counts are read with it", func(t *testing.T) {
		r, m := getInstance(t)
		task := projectsPkg.Task{ID: tid, Number: 42, Project: pid, Name: "T"}
		m.projects.ExpectedCalls = nil
		m.projects.On("GetTaskByNumber", mock.Anything, wsID, int64(42), mock.Anything).Return(task, nil).Once()
		m.projects.On("Get", mock.Anything, pid).Return(newProjectMock(t, pid, wsID), nil).Once()
		counted := task
		counted.SubTasksCount, counted.SubTasksDoneCount = 5, 2
		m.projects.On("TaskFamily", mock.Anything, task).Return(counted, (*projectsPkg.TaskParent)(nil), nil).Once()

		resp, err := r.HandleGetTaskByNumber(t.Context(), projects.GetTaskByNumberInput{Number: 42, WorkspaceID: wsID})
		require.NoError(t, err)
		out, ok := resp.Response.(projects.TaskOutput)
		require.True(t, ok)
		assert.Nil(t, out.Parent)
		assert.Equal(t, uint64(5), out.SubTasksCount)
		assert.Equal(t, uint64(2), out.SubTasksDoneCount)
	})

	t.Run("unknown number is 404", func(t *testing.T) {
		r, m := getInstance(t)
		m.projects.On("GetTaskByNumber", mock.Anything, wsID, int64(9), mock.Anything).
			Return(projectsPkg.Task{}, projectsPkg.ErrNoSuchTask).Once()

		_, err := r.HandleGetTaskByNumber(t.Context(), projects.GetTaskByNumberInput{Number: 9, WorkspaceID: wsID})
		requireRestError(t, err, resterrors.NotFound)
	})

	t.Run("a task of a private project the caller can't see is 404", func(t *testing.T) {
		r, m := getInstance(t)
		uid := types.NewIDV7Random()
		ws := testhelpers.GetTestWorkspace(t)
		ws.On("ID").Return(wsID).Maybe()
		ws.On("IsAdmin", mock.Anything, uid).Return(false, nil).Once()
		p := projectsMocks.NewProject(t)
		p.On("ArchivedAt").Return((*time.Time)(nil)).Maybe()
		p.On("ID").Return(pid).Maybe()
		p.On("Workspace").Return(wsID).Maybe()
		p.On("Private").Return(true).Maybe()
		p.On("IsMember", mock.Anything, uid).Return(false, nil).Once()
		m.projects.On("GetTaskByNumber", mock.Anything, wsID, int64(42), mock.Anything).
			Return(projectsPkg.Task{ID: tid, Number: 42, Project: pid, Name: "T"}, nil).Once()
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()

		ctx := authctx.WithUser(t.Context(), testhelpers.GetTestUser(t, uid))
		_, err := r.HandleGetTaskByNumber(
			ctx,
			projects.GetTaskByNumberInput{Number: 42, WorkspaceID: wsID, Workspace: ws},
		)
		requireRestError(t, err, resterrors.NotFound)
	})

	t.Run("the pages with a to-do linked to the task, as the caller sees them", func(t *testing.T) {
		r, m := getInstance(t)
		uid := types.NewIDV7Random()
		ws := testhelpers.GetTestWorkspace(t)
		ws.On("ID").Return(wsID).Maybe()
		ws.On("IsAdmin", mock.Anything, uid).Return(false, nil)
		m.projects.On("GetTaskByNumber", mock.Anything, wsID, int64(42), mock.Anything).
			Return(projectsPkg.Task{ID: tid, Number: 42, Project: pid, Name: "T"}, nil).Once()
		m.projects.On("Get", mock.Anything, pid).Return(newProjectMock(t, pid, wsID), nil).Once()
		page := types.NewIDV7Random()
		m.documents.On("List", mock.Anything, mock.MatchedBy(func(l docsModule.ListParams) bool {
			return l.Workspace == wsID && l.TodoTask != nil && *l.TodoTask == tid &&
				l.Viewer != nil && l.Viewer.User == uid && !l.Viewer.Admin
		})).Return([]docsModule.Document{{ID: page, Name: "Release plan"}}, int64(1), nil).Once()

		ctx := authctx.WithUser(t.Context(), testhelpers.GetTestUser(t, uid))
		resp, err := r.HandleGetTaskByNumber(
			ctx,
			projects.GetTaskByNumberInput{Number: 42, WorkspaceID: wsID, Workspace: ws},
		)
		require.NoError(t, err)
		out, ok := resp.Response.(projects.TaskOutput)
		require.True(t, ok)
		assert.Equal(t, []projects.TodoPageOutput{{ID: page, Name: "Release plan"}}, out.TodoPages)
		require.NoError(t, rest.Validator.Struct(out))
	})
}
