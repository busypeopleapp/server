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
)

func Test_Resource_HandleGetTasks(t *testing.T) {
	wsID := types.NewIDV7Random()
	pid := types.NewIDV7Random()

	// makeInput stages the workspace + project mocks shared by every
	// subtest. Each subtest then tweaks only the input field it cares
	// about and asserts on the captured ListTasksParams.
	makeInput := func(t *testing.T) (*projects.Resources, *mocks, projects.GetTasksInput) {
		t.Helper()
		r, m := getInstance(t)
		p := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()

		in := projects.GetTasksInput{ID: pid,
			WorkspaceID: wsID}
		return r, m, in
	}

	// expectList captures the ListTasksParams forwarded by the handler
	// so the test can assert on the (Order, OrderDesc) pair. Returns an
	// empty result set; pagination math is exercised elsewhere.
	expectList := func(m *mocks, captured *projectsPkg.ListTasksParams) {
		m.projects.On("ListTasks", mock.Anything, mock.MatchedBy(func(p projectsPkg.ListTasksParams) bool {
			*captured = p
			return p.Project == pid
		})).Return([]projectsPkg.Task{}, int64(0), nil).Once()
	}

	t.Run("default request leaves Order/OrderDesc zero-valued", func(t *testing.T) {
		r, m, in := makeInput(t)
		// `default:"created"` on the query tag is applied by the input
		// parser, not by zero-valuing — but the parser only runs in
		// the gen.go path. Calling the handler directly leaves Order
		// empty, which the domain treats as the default (id DESC).
		var got projectsPkg.ListTasksParams
		expectList(m, &got)

		resp, err := r.HandleGetTasks(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, projectsPkg.ListTasksOrder(""), got.Order)
		assert.False(t, got.OrderDesc)
	})

	t.Run("completed_only and completed are forwarded independently", func(t *testing.T) {
		for _, tc := range []struct{ completed, only bool }{{false, false}, {true, false}, {false, true}} {
			r, m, in := makeInput(t)
			in.Completed = tc.completed
			in.CompletedOnly = tc.only
			var got projectsPkg.ListTasksParams
			expectList(m, &got)

			_, err := r.HandleGetTasks(t.Context(), in)
			require.NoError(t, err)
			assert.Equal(t, tc.completed, got.Completed)
			assert.Equal(t, tc.only, got.CompletedOnly)
		}
	})

	t.Run("exclude_closed is forwarded", func(t *testing.T) {
		r, m, in := makeInput(t)
		in.Completed, in.ExcludeClosed = true, true
		var got projectsPkg.ListTasksParams
		expectList(m, &got)

		_, err := r.HandleGetTasks(t.Context(), in)
		require.NoError(t, err)
		assert.True(t, got.Completed)
		assert.True(t, got.ExcludeClosed)
	})

	t.Run("every named order forwards verbatim", func(t *testing.T) {
		cases := []struct {
			raw  string
			want projectsPkg.ListTasksOrder
		}{
			{"created", projectsPkg.OrderTasksCreated},
			{"name", projectsPkg.OrderTasksName},
			{"assignee", projectsPkg.OrderTasksAssignee},
			{"due_date", projectsPkg.OrderTasksDueDate},
			{"done_at", projectsPkg.OrderTasksDoneAt},
		}
		for _, c := range cases {
			t.Run(c.raw, func(t *testing.T) {
				r, m, in := makeInput(t)
				in.Order = c.raw
				var got projectsPkg.ListTasksParams
				expectList(m, &got)

				_, err := r.HandleGetTasks(t.Context(), in)
				require.NoError(t, err)
				assert.Equal(t, c.want, got.Order)
				assert.False(t, got.OrderDesc, "OrderDesc must default to false")
			})
		}
	})

	t.Run("Name filter is forwarded as a *string when non-empty", func(t *testing.T) {
		// An empty `Name` should leave the domain param nil (otherwise
		// the SQL would run a pointless ILIKE '%%' on every request).
		// A non-empty `Name` propagates verbatim — the input parser
		// already trimmed whitespace before we got here.
		r, m, in := makeInput(t)
		in.Name = "needle"
		var got projectsPkg.ListTasksParams
		expectList(m, &got)

		_, err := r.HandleGetTasks(t.Context(), in)
		require.NoError(t, err)
		require.NotNil(t, got.Name)
		assert.Equal(t, "needle", *got.Name)
	})

	t.Run("Empty Name leaves the domain field nil", func(t *testing.T) {
		r, m, in := makeInput(t)
		in.Name = ""
		var got projectsPkg.ListTasksParams
		expectList(m, &got)

		_, err := r.HandleGetTasks(t.Context(), in)
		require.NoError(t, err)
		assert.Nil(t, got.Name)
	})

	t.Run("Assignee multi-value list forwarded as a slice", func(t *testing.T) {
		// Repeating `?assignee=...` produces a slice; the handler must
		// pass that slice straight through. The all-zeros sentinel for
		// "unassigned" lives in the slice unchanged — translation
		// happens in SQL, not in the handler.
		r, m, in := makeInput(t)
		u1 := types.NewIDV7Random()
		u2 := types.NewIDV7Random()
		in.Assignee = []types.IDV7{u1, {}, u2}
		var got projectsPkg.ListTasksParams
		expectList(m, &got)

		_, err := r.HandleGetTasks(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, []types.IDV7{u1, {}, u2}, got.Assignee)
	})

	t.Run("Empty Assignee list leaves the domain field nil", func(t *testing.T) {
		r, m, in := makeInput(t)
		in.Assignee = nil
		var got projectsPkg.ListTasksParams
		expectList(m, &got)

		_, err := r.HandleGetTasks(t.Context(), in)
		require.NoError(t, err)
		assert.Nil(t, got.Assignee)
	})

	t.Run("Status multi-value list forwarded as a slice", func(t *testing.T) {
		r, m, in := makeInput(t)
		s1 := types.NewIDV7Random()
		s2 := types.NewIDV7Random()
		in.Status = []types.IDV7{s1, s2, {}}
		var got projectsPkg.ListTasksParams
		expectList(m, &got)

		_, err := r.HandleGetTasks(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, []types.IDV7{s1, s2, {}}, got.Status)
	})

	t.Run("Empty Status list leaves the domain field nil", func(t *testing.T) {
		r, m, in := makeInput(t)
		in.Status = nil
		var got projectsPkg.ListTasksParams
		expectList(m, &got)

		_, err := r.HandleGetTasks(t.Context(), in)
		require.NoError(t, err)
		assert.Nil(t, got.Status)
	})

	t.Run("Default request hides archived + completed (both false)", func(t *testing.T) {
		// The two toggles default to false, which is the typical
		// kanban-view default: archived AND completed tasks are
		// hidden. The handler forwards the zero values unchanged.
		r, m, in := makeInput(t)
		var got projectsPkg.ListTasksParams
		expectList(m, &got)

		_, err := r.HandleGetTasks(t.Context(), in)
		require.NoError(t, err)
		assert.False(t, got.Archived)
		assert.False(t, got.Completed)
	})

	t.Run("?archived=true also includes archived tasks", func(t *testing.T) {
		r, m, in := makeInput(t)
		in.Archived = true
		var got projectsPkg.ListTasksParams
		expectList(m, &got)

		_, err := r.HandleGetTasks(t.Context(), in)
		require.NoError(t, err)
		assert.True(t, got.Archived)
		assert.False(t, got.Completed)
	})

	t.Run("SubTasksCount from the domain reaches TaskOutput", func(t *testing.T) {
		// Direct check that getTaskOutput propagates the count.
		// We don't go through the SQL mock: just inject a domain task
		// with a known count and confirm the response carries it.
		r, m := getInstance(t)
		p := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()
		tid := types.NewIDV7Random()
		m.projects.On("ListTasks", mock.Anything, mock.Anything).
			Return([]projectsPkg.Task{
				{ID: tid, Project: pid, Name: "Parent", SubTasksCount: 4},
			}, int64(1), nil).Once()

		in := projects.GetTasksInput{ID: pid,
			WorkspaceID: wsID}

		resp, err := r.HandleGetTasks(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(projects.ListedTasksOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		assert.Equal(t, uint64(4), out.List[0].SubTasksCount)
	})

	t.Run("?assigned=true forwards *true to the domain", func(t *testing.T) {
		// Tri-state: a pointer-to-true reaches the domain, which the
		// SQL layer turns into `assignee IS NOT NULL`.
		r, m, in := makeInput(t)
		yes := true
		in.Assigned = &yes
		var got projectsPkg.ListTasksParams
		expectList(m, &got)

		_, err := r.HandleGetTasks(t.Context(), in)
		require.NoError(t, err)
		require.NotNil(t, got.Assigned)
		assert.True(t, *got.Assigned)
		assert.Nil(t, got.WithStatus)
	})

	t.Run("?assigned=false forwards *false to the domain", func(t *testing.T) {
		r, m, in := makeInput(t)
		no := false
		in.Assigned = &no
		var got projectsPkg.ListTasksParams
		expectList(m, &got)

		_, err := r.HandleGetTasks(t.Context(), in)
		require.NoError(t, err)
		require.NotNil(t, got.Assigned)
		assert.False(t, *got.Assigned)
	})

	t.Run("?with_status=false forwards *false to the domain", func(t *testing.T) {
		r, m, in := makeInput(t)
		no := false
		in.WithStatus = &no
		var got projectsPkg.ListTasksParams
		expectList(m, &got)

		_, err := r.HandleGetTasks(t.Context(), in)
		require.NoError(t, err)
		require.NotNil(t, got.WithStatus)
		assert.False(t, *got.WithStatus)
		assert.Nil(t, got.Assigned)
	})

	t.Run("Omitting tri-state params leaves both nil", func(t *testing.T) {
		// The default request must not pass any filter on either
		// nullable column — the SQL only sees NULL nargs.
		r, m, in := makeInput(t)
		var got projectsPkg.ListTasksParams
		expectList(m, &got)

		_, err := r.HandleGetTasks(t.Context(), in)
		require.NoError(t, err)
		assert.Nil(t, got.Assigned)
		assert.Nil(t, got.WithStatus)
	})

	t.Run("?with_due=true forwards *true to the domain", func(t *testing.T) {
		// Tri-state mirror of with_status: a pointer-to-true reaches
		// the domain, which the SQL turns into `due_date IS NOT NULL`.
		r, m, in := makeInput(t)
		yes := true
		in.WithDue = &yes
		var got projectsPkg.ListTasksParams
		expectList(m, &got)

		_, err := r.HandleGetTasks(t.Context(), in)
		require.NoError(t, err)
		require.NotNil(t, got.WithDue)
		assert.True(t, *got.WithDue)
	})

	t.Run("?with_due=false forwards *false to the domain", func(t *testing.T) {
		r, m, in := makeInput(t)
		no := false
		in.WithDue = &no
		var got projectsPkg.ListTasksParams
		expectList(m, &got)

		_, err := r.HandleGetTasks(t.Context(), in)
		require.NoError(t, err)
		require.NotNil(t, got.WithDue)
		assert.False(t, *got.WithDue)
	})

	t.Run("DueAfter/DueBefore bounds are forwarded when set", func(t *testing.T) {
		r, m, in := makeInput(t)
		after := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		before := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
		in.DueAfter = &after
		in.DueBefore = &before
		var got projectsPkg.ListTasksParams
		expectList(m, &got)

		_, err := r.HandleGetTasks(t.Context(), in)
		require.NoError(t, err)
		require.NotNil(t, got.DueAfter)
		require.NotNil(t, got.DueBefore)
		assert.Equal(t, after, *got.DueAfter)
		assert.Equal(t, before, *got.DueBefore)
	})

	t.Run("Omitting due filters leaves them nil", func(t *testing.T) {
		r, m, in := makeInput(t)
		var got projectsPkg.ListTasksParams
		expectList(m, &got)

		_, err := r.HandleGetTasks(t.Context(), in)
		require.NoError(t, err)
		assert.Nil(t, got.WithDue)
		assert.Nil(t, got.DueAfter)
		assert.Nil(t, got.DueBefore)
	})

	t.Run("?completed=true also includes completed tasks", func(t *testing.T) {
		r, m, in := makeInput(t)
		in.Completed = true
		var got projectsPkg.ListTasksParams
		expectList(m, &got)

		_, err := r.HandleGetTasks(t.Context(), in)
		require.NoError(t, err)
		assert.False(t, got.Archived)
		assert.True(t, got.Completed)
	})

	t.Run("OrderDesc=true is forwarded alongside the chosen order", func(t *testing.T) {
		r, m, in := makeInput(t)
		in.Order = "name"
		in.OrderDesc = true
		var got projectsPkg.ListTasksParams
		expectList(m, &got)

		_, err := r.HandleGetTasks(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, projectsPkg.OrderTasksName, got.Order)
		assert.True(t, got.OrderDesc)
	})

	t.Run("sub_tasks=nested lists parents with their matching sub-tasks", func(t *testing.T) {
		r, m, in := makeInput(t)
		in.SubTasks = "nested"
		parent, sub, top := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		var got projectsPkg.ListTasksParams
		m.projects.On("ListTasksNested", mock.Anything, mock.MatchedBy(func(p projectsPkg.ListTasksParams) bool {
			got = p
			return p.Project == pid
		})).Return([]projectsPkg.NestedTask{
			{
				ID: parent, Project: pid,
				SubTasks: []projectsPkg.Task{{ID: sub, Project: pid, ParentTask: types.NewNullIDV7FromIDV7(&parent)}},
			},
			{ID: top, Project: pid, Matches: true},
		}, int64(2), nil).Once()

		resp, err := r.HandleGetTasks(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(projects.ListedTasksOutput)
		require.True(t, ok)
		require.Len(t, out.List, 2)
		assert.Equal(t, parent, out.List[0].ID)
		assert.Equal(t, new(false), out.List[0].Matches)
		require.Len(t, out.List[0].SubTasks, 1)
		assert.Equal(t, sub, out.List[0].SubTasks[0].ID)
		assert.Equal(t, top, out.List[1].ID)
		assert.Equal(t, new(true), out.List[1].Matches)
		assert.Empty(t, out.List[1].SubTasks)
		assert.Nil(t, got.ParentTask)
	})

	t.Run("sub_tasks_completed is forwarded to the nested listing", func(t *testing.T) {
		r, m, in := makeInput(t)
		in.SubTasks = "nested"
		in.SubTasksCompleted = true
		m.projects.On("ListTasksNested", mock.Anything, mock.MatchedBy(func(p projectsPkg.ListTasksParams) bool {
			return p.SubTasksCompleted && !p.Completed
		})).Return([]projectsPkg.NestedTask{}, int64(0), nil).Once()

		_, err := r.HandleGetTasks(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("sub_tasks=nested with parent_task is 422", func(t *testing.T) {
		r, _, in := makeInput(t)
		in.SubTasks = "nested"
		parent := types.NewIDV7Random()
		in.ParentTask = types.NewNullIDV7FromIDV7(&parent)

		_, err := r.HandleGetTasks(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})
}
