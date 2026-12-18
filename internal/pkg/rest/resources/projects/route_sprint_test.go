package projects_test

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/projects"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// sprintSettings are weekly sprints starting on Monday 2026-11-02, with
// `current` the current sprint; disabled when `current` is 0.
func sprintSettings(current int32) projectsPkg.SprintSettings {
	if current == 0 {
		return projectsPkg.SprintSettings{Current: 1}
	}
	monday, length := time.Monday, int32(7)
	begin := time.Date(2026, time.November, 2, 0, 0, 0, 0, time.UTC)
	return projectsPkg.SprintSettings{
		Enabled: true, StartDay: &monday, LengthDays: &length, BeginDate: &begin, Current: current,
	}
}

// sprintEnv wires a project with the given sprint settings and a caller
// who is a project member, admin or not.
func sprintEnv(
	t *testing.T, pid, wsID types.IDV7, c boardCaller, settings projectsPkg.SprintSettings,
) (*projects.Resources, *mocks, wsPkg.Workspace) {
	t.Helper()
	r, m := getInstance(t)
	ws := testhelpers.GetTestWorkspace(t)
	ws.On("IsAdmin", mock.Anything, c.id).Return(false, nil).Maybe()
	p := newSprintProjectMock(t, pid, wsID, settings)
	p.On("IsMember", mock.Anything, c.id).Return(true, nil).Maybe()
	p.On("IsAdmin", mock.Anything, c.id).Return(c.projectAdmin, nil).Maybe()
	m.projects.On("Get", mock.Anything, pid).Return(p, nil)
	return r, m, ws
}

func Test_Resource_Sprints(t *testing.T) {
	wsID, pid := types.NewIDV7Random(), types.NewIDV7Random()
	member := boardCaller{id: types.NewIDV7Random()}
	admin := boardCaller{id: types.NewIDV7Random(), projectAdmin: true}

	getSprints := func(t *testing.T, r *projects.Resources, ws wsPkg.Workspace, rangeValue string, upcoming int32) []projects.SprintOutput {
		t.Helper()
		in := projects.GetSprintsInput{
			RangeValue: rangeValue,
			ID:         pid, WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, member.id),
			Upcoming: upcoming,
		}
		require.Nil(t, in.UnmarshalHeaders(t.Context()))
		resp, err := r.HandleGetSprints(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(projects.SprintsOutput)
		require.True(t, ok)
		return out.List
	}

	t.Run("lists sprints with their task counts, forwarding the page", func(t *testing.T) {
		r, m, ws := sprintEnv(t, pid, wsID, member, sprintSettings(3))
		s2, s3 := sprintSettings(3).Sprint(2), sprintSettings(3).Sprint(3)
		s3.TasksCount, s3.DoneTasksCount = 7, 2
		m.projects.On("ListSprints", mock.Anything, pid, projectsPkg.ListSprintsParams{Upcoming: 3, Limit: 2, Offset: 1}).
			Return([]projectsPkg.Sprint{s2, s3}, int64(6), nil).
			Once()

		list := getSprints(t, r, ws, "items=1-2", 3)
		require.Len(t, list, 2)
		assert.Equal(t, projects.SprintOutput{
			Number: 2, StartDate: "2026-11-09", EndDate: "2026-11-15", Closed: true,
		}, list[0])
		assert.Equal(t, projects.SprintOutput{
			Number: 3, StartDate: "2026-11-16", EndDate: "2026-11-22", Current: true, TasksCount: 7, DoneTasksCount: 2,
		}, list[1])
	})

	t.Run("the list is empty while sprints are disabled", func(t *testing.T) {
		r, _, ws := sprintEnv(t, pid, wsID, member, sprintSettings(0))
		assert.Empty(t, getSprints(t, r, ws, "", 3))
	})

	t.Run("the list is empty when sprints were turned off meanwhile", func(t *testing.T) {
		r, m, ws := sprintEnv(t, pid, wsID, member, sprintSettings(2))
		m.projects.On("ListSprints", mock.Anything, pid, mock.Anything).
			Return([]projectsPkg.Sprint(nil), int64(0), projectsPkg.ErrSprintsDisabled).Once()
		assert.Empty(t, getSprints(t, r, ws, "", 3))
	})

	t.Run("a sprint is read by number or as current, with its counts", func(t *testing.T) {
		for path, number := range map[string]int32{"1": 1, "current": 2, "5": 5} {
			r, m, ws := sprintEnv(t, pid, wsID, member, sprintSettings(2))
			sprint := sprintSettings(2).Sprint(number)
			sprint.TasksCount, sprint.DoneTasksCount = 4, 1
			m.projects.On("GetSprint", mock.Anything, pid, number).Return(sprint, nil).Once()

			resp, err := r.HandleGetSprint(t.Context(), projects.GetSprintInput{
				ID: pid, Sprint: path, WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, member.id),
			})
			require.NoError(t, err, path)
			out, ok := resp.Response.(projects.SprintOutput)
			require.True(t, ok)
			assert.Equal(t, uint32(number), out.Number, path)
			assert.Equal(t, uint64(4), out.TasksCount, path)
			assert.Equal(t, uint64(1), out.DoneTasksCount, path)
		}
	})

	t.Run("an invalid sprint, or disabled sprints, are 404", func(t *testing.T) {
		for _, tc := range []struct {
			path    string
			current int32
		}{{"0", 2}, {"x", 2}, {"current", 0}} {
			r, _, ws := sprintEnv(t, pid, wsID, member, sprintSettings(tc.current))
			_, err := r.HandleGetSprint(t.Context(), projects.GetSprintInput{
				ID: pid, Sprint: tc.path, WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, member.id),
			})
			requireRestError(t, err, resterrors.NotFound)
		}
	})

	t.Run("sprints turned off meanwhile are 404", func(t *testing.T) {
		r, m, ws := sprintEnv(t, pid, wsID, member, sprintSettings(2))
		m.projects.On("GetSprint", mock.Anything, pid, int32(2)).
			Return(projectsPkg.Sprint{}, projectsPkg.ErrSprintsDisabled).Once()
		_, err := r.HandleGetSprint(t.Context(), projects.GetSprintInput{
			ID: pid, Sprint: "current", WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, member.id),
		})
		requireRestError(t, err, resterrors.NotFound)
	})

	t.Run("an admin closes the current sprint", func(t *testing.T) {
		r, m, ws := sprintEnv(t, pid, wsID, admin, sprintSettings(2))
		next := sprintSettings(3).Sprint(3)
		m.projects.On("CloseSprint", mock.Anything, pid,
			mock.MatchedBy(func(a *types.IDV7) bool { return a != nil && *a == admin.id }),
		).Return(next, nil).Once()

		resp, err := r.HandlePostCloseSprint(t.Context(), projects.PostCloseSprintInput{
			ID: pid, WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, admin.id),
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, projects.SprintOutput{
			Number: 3, StartDate: "2026-11-16", EndDate: "2026-11-22", Current: true,
		}, resp.Response)
	})

	t.Run("a member cannot close the sprint", func(t *testing.T) {
		r, _, ws := sprintEnv(t, pid, wsID, member, sprintSettings(2))
		_, err := r.HandlePostCloseSprint(t.Context(), projects.PostCloseSprintInput{
			ID: pid, WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, member.id),
		})
		requireRestError(t, err, resterrors.Forbidden)
	})

	t.Run("close errors are mapped", func(t *testing.T) {
		for _, err := range []error{projectsPkg.ErrSprintsDisabled, projectsPkg.ErrSprintAlreadyClosed} {
			r, m, ws := sprintEnv(t, pid, wsID, admin, sprintSettings(2))
			m.projects.On("CloseSprint", mock.Anything, pid, mock.Anything).
				Return(projectsPkg.Sprint{}, err).Once()

			_, gotErr := r.HandlePostCloseSprint(t.Context(), projects.PostCloseSprintInput{
				ID: pid, WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, admin.id),
			})
			requireRestError(t, gotErr, resterrors.Conflict)
		}
	})

	t.Run("an unexpected close error is not a REST error", func(t *testing.T) {
		r, m, ws := sprintEnv(t, pid, wsID, admin, sprintSettings(2))
		m.projects.On("CloseSprint", mock.Anything, pid, mock.Anything).
			Return(projectsPkg.Sprint{}, errors.New("boom")).Once()

		_, err := r.HandlePostCloseSprint(t.Context(), projects.PostCloseSprintInput{
			ID: pid, WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, admin.id),
		})
		require.Error(t, err)
		var restErr *resterrors.Error
		assert.NotErrorAs(t, err, &restErr)
	})
}

func Test_Resource_TaskSprintFilter(t *testing.T) {
	wsID, pid := types.NewIDV7Random(), types.NewIDV7Random()

	list := func(t *testing.T, settings projectsPkg.SprintSettings, in projects.GetTasksInput) (projectsPkg.ListTasksParams, error) {
		t.Helper()
		r, m := getInstance(t)
		m.projects.On("Get", mock.Anything, pid).Return(newSprintProjectMock(t, pid, wsID, settings), nil).Once()
		var got projectsPkg.ListTasksParams
		m.projects.On("ListTasks", mock.Anything, mock.MatchedBy(func(p projectsPkg.ListTasksParams) bool {
			got = p
			return true
		})).Return([]projectsPkg.Task{}, int64(0), nil).Maybe()
		in.ID, in.WorkspaceID = pid, wsID
		_, err := r.HandleGetTasks(t.Context(), in)
		return got, err
	}

	t.Run("numbers and current are resolved", func(t *testing.T) {
		with := true
		got, err := list(
			t,
			sprintSettings(4),
			projects.GetTasksInput{Sprint: []string{"2", "current"}, WithSprint: &with},
		)
		require.NoError(t, err)
		assert.Equal(t, []int32{2, 4}, got.Sprint)
		assert.Equal(t, &with, got.WithSprint)
	})

	t.Run("an invalid sprint is a 422", func(t *testing.T) {
		_, err := list(t, sprintSettings(4), projects.GetTasksInput{Sprint: []string{"0"}})
		requireRestError(t, err, resterrors.InvalidRequest)
	})

	t.Run("the filter is ignored while sprints are disabled", func(t *testing.T) {
		got, err := list(t, sprintSettings(0), projects.GetTasksInput{Sprint: []string{"x"}})
		require.NoError(t, err)
		assert.Empty(t, got.Sprint)
	})
}

func Test_Resource_TaskSprintOutput(t *testing.T) {
	wsID, pid, tid := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	sprint := int32(2)

	for _, tc := range []struct {
		name     string
		settings projectsPkg.SprintSettings
		want     *uint32
	}{
		{"shown while enabled", sprintSettings(1), new(uint32(sprint))},
		{"hidden while disabled", sprintSettings(0), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, m := getInstance(t)
			m.projects.On("Get", mock.Anything, pid).Return(newSprintProjectMock(t, pid, wsID, tc.settings), nil).Once()
			m.projects.On("ListTasks", mock.Anything, mock.Anything).
				Return([]projectsPkg.Task{{ID: tid, Project: pid, Name: "T", Sprint: &sprint}}, int64(1), nil).Once()

			resp, err := r.HandleGetTasks(t.Context(), projects.GetTasksInput{ID: pid, WorkspaceID: wsID})
			require.NoError(t, err)
			out, ok := resp.Response.(projects.ListedTasksOutput)
			require.True(t, ok)
			require.Len(t, out.List, 1)
			assert.Equal(t, tc.want, out.List[0].Sprint)
		})
	}
}
