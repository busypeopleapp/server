package projectgroups_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/projectgroups"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/statusesrest"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_GroupTaskStatuses(t *testing.T) {
	ws, uid, gid, sid := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	status := projectsPkg.TaskStatus{ID: sid, Group: types.NewNullIDV7FromIDV7(&gid), Name: "Review", FromTodo: true}

	t.Run("readers get the group's statuses, scoped to the group", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("GroupLabelsReadable", mock.Anything, ws, gid, mock.Anything).Return([]types.IDV7{}, nil).Once()
		m.On("ListGroupTaskStatuses", mock.Anything, gid).Return([]projectsPkg.TaskStatus{status}, nil).Once()

		resp, err := r.HandleGetTaskStatuses(t.Context(), projectgroups.GetTaskStatusesInput{
			ID: gid, WorkspaceID: ws, User: testhelpers.GetTestUser(t, uid),
		})
		require.NoError(t, err)
		list := resp.Response.(statusesrest.TaskStatusesOutput).List
		require.Len(t, list, 1)
		assert.Equal(t, statusesrest.ScopeGroup, list[0].Scope)
		assert.Equal(t, types.NewNullIDV7FromIDV7(&gid), list[0].Group)
	})

	t.Run("a group admin creates one", func(t *testing.T) {
		r, m := getInstance(t)
		expectGetGroup(m, uid, group(gid, ws, projectsPkg.GroupRoleAdmin))
		m.On("CreateTaskStatus", mock.Anything, mock.MatchedBy(func(p projectsPkg.CreateTaskStatusParams) bool {
			return p.Group != nil && *p.Group == gid && p.Name == "Review" && p.FromTodo
		})).Return(status, nil).Once()

		in := projectgroups.PostTaskStatusInput{ID: gid, WorkspaceID: ws, User: testhelpers.GetTestUser(t, uid)}
		in.Name, in.FromTodo = "Review", true
		resp, err := r.HandlePostTaskStatus(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
	})

	t.Run("a member may not change them", func(t *testing.T) {
		r, m := getInstance(t)
		expectGetGroup(m, uid, group(gid, ws, projectsPkg.GroupRoleMember))

		_, err := r.HandleDeleteTaskStatus(t.Context(), projectgroups.TaskStatusInput{
			ID: gid, WorkspaceID: ws, User: testhelpers.GetTestUser(t, uid), StatusID: sid,
		})
		requireRESTError(t, err, resterrors.Forbidden)
	})

	t.Run("a group admin makes one complete its tasks, a member may not", func(t *testing.T) {
		in := projectgroups.PatchTaskStatusInput{
			ID: gid, StatusID: sid,
		}
		in.WorkspaceID, in.User, in.Completes = ws, testhelpers.GetTestUser(t, uid), new(true)

		r, m := getInstance(t)
		expectGetGroup(m, uid, group(gid, ws, projectsPkg.GroupRoleAdmin))
		m.On("GroupTaskStatus", mock.Anything, gid, sid).Return(status, nil).Once()
		completing := status
		completing.Completes, completing.OpenTasks = true, new(int64(2))
		m.On("UpdateTaskStatus", mock.Anything, sid, projectsPkg.UpdateTaskStatusParams{Completes: new(true)}).
			Return(completing, nil).Once()
		resp, err := r.HandlePatchTaskStatus(t.Context(), in)
		require.NoError(t, err)
		out := resp.Response.(statusesrest.TaskStatusOutput)
		assert.True(t, out.Completes)
		assert.Equal(t, new(int64(2)), out.OpenTasks)

		r, m = getInstance(t)
		expectGetGroup(m, uid, group(gid, ws, projectsPkg.GroupRoleMember))
		_, err = r.HandlePatchTaskStatus(t.Context(), in)
		requireRESTError(t, err, resterrors.Forbidden)
	})

	t.Run("another group's status is missing", func(t *testing.T) {
		r, m := getInstance(t)
		expectGetGroup(m, uid, group(gid, ws, projectsPkg.GroupRoleAdmin))
		m.On("GroupTaskStatus", mock.Anything, gid, sid).
			Return(projectsPkg.TaskStatus{}, projectsPkg.ErrNoSuchTaskStatus).
			Once()

		_, err := r.HandleDeleteTaskStatus(t.Context(), projectgroups.TaskStatusInput{
			ID: gid, WorkspaceID: ws, User: testhelpers.GetTestUser(t, uid), StatusID: sid,
		})
		requireRESTError(t, err, resterrors.NotFound)
	})

	t.Run("a status a task of an inheriting project uses is not deleted", func(t *testing.T) {
		r, m := getInstance(t)
		expectGetGroup(m, uid, group(gid, ws, projectsPkg.GroupRoleAdmin))
		m.On("GroupTaskStatus", mock.Anything, gid, sid).Return(status, nil).Once()
		m.On("DeleteTaskStatus", mock.Anything, sid).
			Return(fmt.Errorf("%w: 2 task(s)", projectsPkg.ErrTaskStatusInUse)).Once()

		_, err := r.HandleDeleteTaskStatus(t.Context(), projectgroups.TaskStatusInput{
			ID: gid, WorkspaceID: ws, User: testhelpers.GetTestUser(t, uid), StatusID: sid,
		})
		requireRESTError(t, err, resterrors.Conflict)
	})
}
