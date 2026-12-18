package projects_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/authctx"
	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/projects"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
)

func Test_Resource_HandleGetByID(t *testing.T) {
	wsID := types.NewIDV7Random()

	t.Run("happy path returns the project", func(t *testing.T) {
		r, m := getInstance(t)

		pid := types.NewIDV7Random()
		p := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()

		in := projects.GetByIDInput{ID: pid,
			WorkspaceID: wsID}

		resp, err := r.HandleGetByID(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(projects.ProjectOutput)
		require.True(t, ok)
		assert.Equal(t, pid, out.ID)
		assert.Equal(t, wsID, out.Workspace)
	})

	t.Run("not found maps to 404", func(t *testing.T) {
		r, m := getInstance(t)

		pid := types.NewIDV7Random()
		m.projects.On("Get", mock.Anything, pid).
			Return(nil, projectsPkg.ErrNoSuchProject).Once()

		in := projects.GetByIDInput{ID: pid,
			WorkspaceID: wsID}

		_, err := r.HandleGetByID(t.Context(), in)
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("project from another workspace is hidden behind 404", func(t *testing.T) {
		// Cross-workspace isolation: even though the project exists, a
		// request scoped to another workspace must not leak it. The
		// handler reports the same 404 as for non-existent projects.
		r, m := getInstance(t)

		pid := types.NewIDV7Random()
		otherWS := types.NewIDV7Random()
		p := newProjectMock(t, pid, otherWS)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()

		in := projects.GetByIDInput{ID: pid,
			WorkspaceID: wsID}

		_, err := r.HandleGetByID(t.Context(), in)
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("private project hidden from non-member (404)", func(t *testing.T) {
		// Visibility rule: a private project must not surface to a
		// caller that is neither a project member nor a workspace
		// admin. The handler returns the same 404 shape as for
		// "project does not exist" — leaking the existence of a
		// private project to outsiders would defeat the visibility
		// model.
		r, m := getInstance(t)

		pid := types.NewIDV7Random()
		userID := types.NewIDV7Random()
		ws := testhelpers.GetTestWorkspace(t)
		ws.On("ID").Return(wsID).Maybe()
		ws.On("IsAdmin", mock.Anything, userID).Return(false, nil).Once()

		p := projectsMocks.NewProject(t)
		p.On("ArchivedAt").Return((*time.Time)(nil)).Maybe()
		p.On("Group").Return((*types.IDV7)(nil)).Maybe()
		p.On("ID").Return(pid).Maybe()
		p.On("Workspace").Return(wsID).Maybe()
		p.On("Private").Return(true).Maybe()
		p.On("MilestonesEnabled").Return(true).Maybe()
		p.On("StatusesFromGroup").Return(false).Maybe()
		p.On("Sprints").Return(projectsPkg.SprintSettings{Current: 1}).Maybe()
		p.On("IsMember", mock.Anything, userID).Return(false, nil).Once()
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()

		in := projects.GetByIDInput{ID: pid,
			WorkspaceID: wsID,
			Workspace:   ws}

		ctx := authctx.WithUser(t.Context(), testhelpers.GetTestUser(t, userID))
		_, err := r.HandleGetByID(ctx, in)
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("private project surfaces to a project member", func(t *testing.T) {
		r, m := getInstance(t)

		pid := types.NewIDV7Random()
		userID := types.NewIDV7Random()
		ws := testhelpers.GetTestWorkspace(t)
		ws.On("ID").Return(wsID).Maybe()
		ws.On("IsAdmin", mock.Anything, userID).Return(false, nil).Once()

		// Build a fresh project mock so Private() returns true reliably
		// — testify mock picks the first matching expectation, so
		// reusing `newProjectMock` would yield Private()=false.
		p := projectsMocks.NewProject(t)
		p.On("ArchivedAt").Return((*time.Time)(nil)).Maybe()
		p.On("Group").Return((*types.IDV7)(nil)).Maybe()
		p.On("ID").Return(pid).Maybe()
		p.On("Workspace").Return(wsID).Maybe()
		p.On("Name").Return("Test Project").Maybe()
		p.On("Slug").Return("test-project").Maybe()
		p.On("Description").Return("").Maybe()
		p.On("LucideIcon").Return("").Maybe()
		p.On("MemberCount").Return(int64(0)).Maybe()
		p.On("AdminCount").Return(int64(0)).Maybe()
		p.On("OpenedTasksCount").Return(int64(0)).Maybe()
		p.On("CreatedAt").Return(time.Now()).Maybe()
		p.On("UpdatedAt").Return(time.Now()).Maybe()
		p.On("Private").Return(true).Maybe()
		p.On("MilestonesEnabled").Return(true).Maybe()
		p.On("StatusesFromGroup").Return(false).Maybe()
		p.On("Sprints").Return(projectsPkg.SprintSettings{Current: 1}).Maybe()
		p.On("IsMember", mock.Anything, userID).Return(true, nil).Once()
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()

		in := projects.GetByIDInput{ID: pid,
			WorkspaceID: wsID,
			Workspace:   ws}

		ctx := authctx.WithUser(t.Context(), testhelpers.GetTestUser(t, userID))
		m.projects.On("CanSwitchStatuses", mock.Anything, mock.Anything, mock.Anything).Return(false, nil).Once()
		resp, err := r.HandleGetByID(ctx, in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("private project surfaces to a workspace admin even when not a member", func(t *testing.T) {
		r, m := getInstance(t)

		pid := types.NewIDV7Random()
		userID := types.NewIDV7Random()
		ws := testhelpers.GetTestWorkspace(t)
		ws.On("ID").Return(wsID).Maybe()
		ws.On("IsAdmin", mock.Anything, userID).Return(true, nil).Once()

		p := projectsMocks.NewProject(t)
		p.On("ArchivedAt").Return((*time.Time)(nil)).Maybe()
		p.On("Group").Return((*types.IDV7)(nil)).Maybe()
		p.On("ID").Return(pid).Maybe()
		p.On("Workspace").Return(wsID).Maybe()
		p.On("Name").Return("Test Project").Maybe()
		p.On("Slug").Return("test-project").Maybe()
		p.On("Description").Return("").Maybe()
		p.On("LucideIcon").Return("").Maybe()
		p.On("MemberCount").Return(int64(0)).Maybe()
		p.On("AdminCount").Return(int64(0)).Maybe()
		p.On("OpenedTasksCount").Return(int64(0)).Maybe()
		p.On("CreatedAt").Return(time.Now()).Maybe()
		p.On("UpdatedAt").Return(time.Now()).Maybe()
		p.On("Private").Return(true).Maybe()
		p.On("MilestonesEnabled").Return(true).Maybe()
		p.On("StatusesFromGroup").Return(false).Maybe()
		p.On("Sprints").Return(projectsPkg.SprintSettings{Current: 1}).Maybe()
		// Workspace admin short-circuits the member check — IsMember is
		// never called.
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()

		in := projects.GetByIDInput{ID: pid,
			WorkspaceID: wsID,
			Workspace:   ws}

		ctx := authctx.WithUser(t.Context(), testhelpers.GetTestUser(t, userID))
		m.projects.On("CanSwitchStatuses", mock.Anything, mock.Anything, mock.Anything).Return(false, nil).Once()
		resp, err := r.HandleGetByID(ctx, in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("unexpected error from domain returns 500", func(t *testing.T) {
		r, m := getInstance(t)

		pid := types.NewIDV7Random()
		m.projects.On("Get", mock.Anything, pid).Return(nil, assert.AnError).Once()

		in := projects.GetByIDInput{ID: pid,
			WorkspaceID: wsID}

		_, err := r.HandleGetByID(t.Context(), in)
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Server, restErr.Type)
	})
}
