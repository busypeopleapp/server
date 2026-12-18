package projects_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/projects"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// milestoneEnv wires a project (milestones on or off) and a caller who
// is a project member, admin or not.
func milestoneEnv(
	t *testing.T, pid, wsID types.IDV7, c boardCaller, enabled bool,
) (*projects.Resources, *mocks, wsPkg.Workspace) {
	t.Helper()
	r, m := getInstance(t)
	ws := testhelpers.GetTestWorkspace(t)
	ws.On("IsAdmin", mock.Anything, c.id).Return(false, nil).Maybe()
	p := newProjectMock(t, pid, wsID, enabled)
	p.On("IsMember", mock.Anything, c.id).Return(true, nil).Maybe()
	p.On("IsAdmin", mock.Anything, c.id).Return(c.projectAdmin, nil).Maybe()
	m.projects.On("Get", mock.Anything, pid).Return(p, nil)
	return r, m, ws
}

func Test_Resource_Milestones(t *testing.T) {
	wsID, pid := types.NewIDV7Random(), types.NewIDV7Random()
	member := boardCaller{id: types.NewIDV7Random()}
	admin := boardCaller{id: types.NewIDV7Random(), projectAdmin: true}

	t.Run("members list milestones", func(t *testing.T) {
		r, m, ws := milestoneEnv(t, pid, wsID, member, true)
		m.projects.On("ListMilestones", mock.Anything, pid, mock.Anything).
			Return([]projectsPkg.Milestone{{ID: types.NewIDV7Random(), Project: pid, Name: "v1"}}, nil).Once()

		resp, err := r.HandleGetMilestones(t.Context(), projects.GetMilestonesInput{
			ID: pid, WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, member.id),
		})
		require.NoError(t, err)
		out, ok := resp.Response.(projects.MilestonesOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
	})

	t.Run("the list is empty while milestones are disabled", func(t *testing.T) {
		r, _, ws := milestoneEnv(t, pid, wsID, member, false)
		resp, err := r.HandleGetMilestones(t.Context(), projects.GetMilestonesInput{
			ID: pid, WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, member.id),
		})
		require.NoError(t, err)
		out, ok := resp.Response.(projects.MilestonesOutput)
		require.True(t, ok)
		assert.Empty(t, out.List)
	})

	t.Run("a milestone is hidden behind 404 while disabled", func(t *testing.T) {
		r, _, ws := milestoneEnv(t, pid, wsID, member, false)
		_, err := r.HandleGetMilestone(t.Context(), projects.GetMilestoneInput{
			ID: pid, MilestoneID: types.NewIDV7Random(), WorkspaceID: wsID, Workspace: ws,
			User: testhelpers.GetTestUser(t, member.id),
		})
		requireRestError(t, err, resterrors.NotFound)
	})

	t.Run("a member reads a milestone with its tasks count", func(t *testing.T) {
		r, m, ws := milestoneEnv(t, pid, wsID, member, true)
		mid := types.NewIDV7Random()
		m.projects.On("GetMilestone", mock.Anything, mid, mock.Anything).
			Return(projectsPkg.Milestone{ID: mid, Project: pid, Name: "v1", TasksCount: 5}, nil).Once()

		resp, err := r.HandleGetMilestone(t.Context(), projects.GetMilestoneInput{
			ID: pid, MilestoneID: mid, WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, member.id),
		})
		require.NoError(t, err)
		out, ok := resp.Response.(projects.MilestoneOutput)
		require.True(t, ok)
		assert.Equal(t, uint64(5), out.TasksCount)
	})

	t.Run("a milestone of another project is 404", func(t *testing.T) {
		r, m, ws := milestoneEnv(t, pid, wsID, member, true)
		mid := types.NewIDV7Random()
		m.projects.On("GetMilestone", mock.Anything, mid, mock.Anything).
			Return(projectsPkg.Milestone{ID: mid, Project: types.NewIDV7Random()}, nil).Once()

		_, err := r.HandleGetMilestone(t.Context(), projects.GetMilestoneInput{
			ID: pid, MilestoneID: mid, WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, member.id),
		})
		requireRestError(t, err, resterrors.NotFound)
	})

	t.Run("an admin creates a milestone with its description", func(t *testing.T) {
		r, m, ws := milestoneEnv(t, pid, wsID, admin, true)
		due := time.Now().UTC().Add(24 * time.Hour)
		doc := expectDescription(m, pid, docsModule.ProfileMilestoneDescription)
		m.documents.On("CreateVersion", mock.Anything, mock.MatchedBy(func(p docsModule.CreateVersionParams) bool {
			return p.Document == doc && len(p.Blocks) == 1
		}), mock.Anything).Return(docsModule.Version{}, nil).Once()
		m.projects.On("CreateMilestone", mock.Anything,
			mock.MatchedBy(func(p projectsPkg.CreateMilestoneParams) bool {
				return p.Project == pid && p.Name == "v1" && p.DueDate != nil &&
					p.DescriptionDocument != nil && *p.DescriptionDocument == doc &&
					p.Actor != nil && *p.Actor == admin.id
			}), mock.Anything,
		).Return(projectsPkg.Milestone{ID: types.NewIDV7Random(), Project: pid, Name: "v1"}, nil).Once()
		m.write.ExpectCommit()

		resp, err := r.HandlePostMilestone(t.Context(), projects.PostMilestoneInput{
			ID: pid, Name: "v1", DueDate: &due,
			Description: []byte(`{"type":"doc","content":[{"type":"paragraph"}]}`),
			WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, admin.id),
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
	})

	t.Run("an invalid description is refused before anything is written", func(t *testing.T) {
		r, m, ws := milestoneEnv(t, pid, wsID, admin, true)
		m.write.ExpectBegin()
		m.write.ExpectRollback()

		_, err := r.HandlePostMilestone(t.Context(), projects.PostMilestoneInput{
			ID: pid, Name: "v1", Description: []byte(`{"type":"paragraph"}`),
			WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, admin.id),
		})
		requireRestError(t, err, resterrors.InvalidDocumentContent)
	})

	t.Run("a member cannot create a milestone", func(t *testing.T) {
		r, _, ws := milestoneEnv(t, pid, wsID, member, true)
		_, err := r.HandlePostMilestone(t.Context(), projects.PostMilestoneInput{
			ID: pid, Name: "v1", WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, member.id),
		})
		requireRestError(t, err, resterrors.Forbidden)
	})

	t.Run("creation errors are mapped", func(t *testing.T) {
		for _, tc := range []struct {
			err error
			typ resterrors.ErrorType
		}{
			{projectsPkg.ErrMilestonesDisabled, resterrors.Conflict},
			{projectsPkg.ErrUsedMilestoneName, resterrors.Conflict},
			{projectsPkg.ErrInvalidMilestoneName, resterrors.InvalidRequest},
		} {
			r, m, ws := milestoneEnv(t, pid, wsID, admin, true)
			expectDescription(m, pid, docsModule.ProfileMilestoneDescription)
			m.projects.On("CreateMilestone", mock.Anything, mock.Anything, mock.Anything).
				Return(projectsPkg.Milestone{}, tc.err).Once()
			m.write.ExpectRollback()
			_, err := r.HandlePostMilestone(t.Context(), projects.PostMilestoneInput{
				ID: pid, Name: "v1", WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, admin.id),
			})
			requireRestError(t, err, tc.typ)
		}
	})

	t.Run("an admin updates, completes and deletes a milestone", func(t *testing.T) {
		r, m, ws := milestoneEnv(t, pid, wsID, admin, true)
		mid := types.NewIDV7Random()
		ms := projectsPkg.Milestone{ID: mid, Project: pid, Name: "v1"}
		m.projects.On("GetMilestone", mock.Anything, mid, mock.Anything).Return(ms, nil).Times(3)
		withTasks := ms
		withTasks.TasksCount = 4
		m.projects.On("UpdateMilestone", mock.Anything, mid,
			mock.MatchedBy(func(p projectsPkg.UpdateMilestoneParams) bool { return p.DueDate.Clear() }),
			mock.Anything,
		).Return(withTasks, nil).Once()
		m.projects.On("SetMilestoneCompleted", mock.Anything, mid, true, mock.Anything, mock.Anything).
			Return(withTasks, nil).
			Once()
		m.projects.On("DeleteMilestone", mock.Anything, mid, mock.Anything, mock.Anything).Return(nil).Once()
		user := testhelpers.GetTestUser(t, admin.id)

		resp, err := r.HandlePatchMilestone(t.Context(), projects.PatchMilestoneInput{
			ID: pid, MilestoneID: mid, DueDate: types.Patch[time.Time]{Set: true},
			WorkspaceID: wsID, Workspace: ws, User: user,
		})
		require.NoError(t, err)
		out, ok := resp.Response.(projects.MilestoneOutput)
		require.True(t, ok)
		assert.Equal(t, uint64(4), out.TasksCount, "PATCH answers with the linked tasks count")

		resp, err = r.HandlePutMilestoneCompleted(t.Context(), projects.PutMilestoneCompletedInput{
			ID: pid, MilestoneID: mid, Completed: true, WorkspaceID: wsID, Workspace: ws, User: user,
		})
		require.NoError(t, err)
		out, ok = resp.Response.(projects.MilestoneOutput)
		require.True(t, ok)
		assert.Equal(t, uint64(4), out.TasksCount, "PUT completed answers with the linked tasks count")
		_, err = r.HandleDeleteMilestone(t.Context(), projects.DeleteMilestoneInput{
			ID: pid, MilestoneID: mid, WorkspaceID: wsID, Workspace: ws, User: user,
		})
		require.NoError(t, err)
	})
}

func Test_Resource_MilestonesHiddenWhenDisabled(t *testing.T) {
	wsID, pid := types.NewIDV7Random(), types.NewIDV7Random()
	member := boardCaller{id: types.NewIDV7Random()}
	mid := types.NewIDV7Random()

	t.Run("task outputs omit the milestone and filters are ignored", func(t *testing.T) {
		r, m, ws := milestoneEnv(t, pid, wsID, member, false)
		m.projects.On("ListTasks", mock.Anything,
			mock.MatchedBy(func(p projectsPkg.ListTasksParams) bool {
				return p.Milestone == nil && p.WithMilestone == nil
			}),
		).Return([]projectsPkg.Task{{ID: types.NewIDV7Random(), Project: pid, Name: "T",
			Milestone: types.NewNullIDV7FromIDV7(&mid)}}, int64(1), nil).Once()

		resp, err := r.HandleGetTasks(t.Context(), projects.GetTasksInput{
			ID: pid, Milestone: []types.IDV7{mid}, WithMilestone: new(true),
			WorkspaceID: wsID, Workspace: ws,
		})
		require.NoError(t, err)
		out, ok := resp.Response.(projects.ListedTasksOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		assert.False(t, out.List[0].Milestone.Valid)
	})

	t.Run("filters are forwarded and the milestone shown when enabled", func(t *testing.T) {
		r, m, ws := milestoneEnv(t, pid, wsID, member, true)
		m.projects.On("ListTasks", mock.Anything,
			mock.MatchedBy(func(p projectsPkg.ListTasksParams) bool {
				return len(p.Milestone) == 1 && p.WithMilestone != nil
			}),
		).Return([]projectsPkg.Task{{ID: types.NewIDV7Random(), Project: pid, Name: "T",
			Milestone: types.NewNullIDV7FromIDV7(&mid)}}, int64(1), nil).Once()

		resp, err := r.HandleGetTasks(t.Context(), projects.GetTasksInput{
			ID: pid, Milestone: []types.IDV7{mid}, WithMilestone: new(true),
			WorkspaceID: wsID, Workspace: ws,
		})
		require.NoError(t, err)
		out, ok := resp.Response.(projects.ListedTasksOutput)
		require.True(t, ok)
		assert.Equal(t, mid, out.List[0].Milestone.IDV7)
	})

	t.Run("board outputs hide the milestone filter", func(t *testing.T) {
		r, m, ws := milestoneEnv(t, pid, wsID, member, false)
		bid := types.NewIDV7Random()
		m.projects.On("GetBoard", mock.Anything, bid, mock.Anything).Return(projectsPkg.Board{
			ID: bid, Project: pid, Name: "B", Milestones: []types.IDV7{mid},
		}, nil).Once()

		resp, err := r.HandleGetBoard(t.Context(), projects.GetBoardInput{
			ID: pid, BoardID: bid, WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, member.id),
		})
		require.NoError(t, err)
		out, ok := resp.Response.(projects.BoardOutput)
		require.True(t, ok)
		assert.Empty(t, out.Milestones)
	})
}

func Test_Resource_TaskMilestoneErrors(t *testing.T) {
	wsID, pid, uid := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	for _, tc := range []struct {
		err error
		typ resterrors.ErrorType
	}{
		{projectsPkg.ErrMilestonesDisabled, resterrors.Conflict},
		{projectsPkg.ErrNoSuchMilestone, resterrors.NotFound},
		{projectsPkg.ErrMilestoneOnSubTask, resterrors.InvalidRequest},
	} {
		r, m, ws := milestoneEnv(t, pid, wsID, boardCaller{id: uid}, true)
		mid := types.NewIDV7Random()
		expectDescription(m, pid, docsModule.ProfileTaskDescription)
		m.projects.On(
			"CreateTask",
			mock.Anything,
			mock.MatchedBy(
				func(p projectsPkg.CreateTaskParams) bool { return p.Milestone != nil && *p.Milestone == mid },
			),
			mock.Anything,
		).Return(projectsPkg.Task{}, tc.err).Once()
		m.write.ExpectRollback()

		_, err := r.HandlePostTask(t.Context(), projects.PostTaskInput{
			ID: pid, Name: "T", Milestone: types.NewNullIDV7FromIDV7(&mid),
			WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, uid),
		})
		requireRestError(t, err, tc.typ)
	}
}

func Test_Resource_HandlePatchTasksBatch_Milestone(t *testing.T) {
	wsID, pid := types.NewIDV7Random(), types.NewIDV7Random()
	member := boardCaller{id: types.NewIDV7Random()}
	mid, t1, t2 := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	for _, tc := range []struct {
		name  string
		patch types.Patch[types.IDV7]
	}{
		{"sets the milestone of every task", types.Patch[types.IDV7]{Set: true, Value: &mid}},
		{"null removes it from every task", types.Patch[types.IDV7]{Set: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, m, ws := milestoneEnv(t, pid, wsID, member, true)
			m.projects.On("BulkUpdateTasks", mock.Anything,
				mock.MatchedBy(func(p projectsPkg.BulkUpdateTasksParams) bool {
					return p.Milestone.Set && (p.Milestone.Value == nil) == (tc.patch.Value == nil)
				}),
			).Return([]projectsPkg.Task{{ID: t1, Project: pid, Name: "A"}, {ID: t2, Project: pid, Name: "B"}}, nil).Once()

			_, err := r.HandlePatchTasksBatch(t.Context(), projects.PatchTasksBatchInput{
				ID: pid, TaskIDs: []types.IDV7{t1, t2}, Milestone: tc.patch,
				WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, member.id),
			})
			require.NoError(t, err)
		})
	}

	t.Run("a batch holding a sub-task is 422", func(t *testing.T) {
		r, m, ws := milestoneEnv(t, pid, wsID, member, true)
		m.projects.On("BulkUpdateTasks", mock.Anything, mock.Anything).
			Return(nil, projectsPkg.ErrMilestoneOnSubTask).Once()

		_, err := r.HandlePatchTasksBatch(t.Context(), projects.PatchTasksBatchInput{
			ID: pid, TaskIDs: []types.IDV7{t1}, Milestone: types.Patch[types.IDV7]{Set: true, Value: &mid},
			WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, member.id),
		})
		requireRestError(t, err, resterrors.InvalidRequest)
	})
}
