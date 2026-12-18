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

func Test_Resource_HandleGetBySlug(t *testing.T) {
	wsID := types.NewIDV7Random()

	t.Run("returns the project of the session workspace", func(t *testing.T) {
		r, m := getInstance(t)
		pid := types.NewIDV7Random()
		p := newProjectMock(t, pid, wsID)
		m.projects.On("GetBySlug", mock.Anything, wsID, "test-project", mock.Anything).Return(p, nil).Once()

		resp, err := r.HandleGetBySlug(t.Context(), projects.GetBySlugInput{Slug: "test-project", WorkspaceID: wsID})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		out, ok := resp.Response.(projects.ProjectOutput)
		require.True(t, ok)
		assert.Equal(t, pid, out.ID)
		assert.Equal(t, "test-project", out.Slug)
	})

	t.Run("unknown slug is 404", func(t *testing.T) {
		r, m := getInstance(t)
		m.projects.On("GetBySlug", mock.Anything, wsID, "nope", mock.Anything).
			Return(nil, projectsPkg.ErrNoSuchProject).Once()

		_, err := r.HandleGetBySlug(t.Context(), projects.GetBySlugInput{Slug: "nope", WorkspaceID: wsID})
		requireRestError(t, err, resterrors.NotFound)
	})

	t.Run("a private project hidden from a non-member is 404", func(t *testing.T) {
		r, m := getInstance(t)
		pid, userID := types.NewIDV7Random(), types.NewIDV7Random()
		ws := testhelpers.GetTestWorkspace(t)
		ws.On("ID").Return(wsID).Maybe()
		ws.On("IsAdmin", mock.Anything, userID).Return(false, nil).Once()
		p := projectsMocks.NewProject(t)
		p.On("ArchivedAt").Return((*time.Time)(nil)).Maybe()
		p.On("ID").Return(pid).Maybe()
		p.On("Workspace").Return(wsID).Maybe()
		p.On("Private").Return(true).Maybe()
		p.On("MilestonesEnabled").Return(true).Maybe()
		p.On("StatusesFromGroup").Return(false).Maybe()
		p.On("Sprints").Return(projectsPkg.SprintSettings{Current: 1}).Maybe()
		p.On("IsMember", mock.Anything, userID).Return(false, nil).Once()
		m.projects.On("GetBySlug", mock.Anything, wsID, "secret", mock.Anything).Return(p, nil).Once()

		ctx := authctx.WithUser(t.Context(), testhelpers.GetTestUser(t, userID))
		_, err := r.HandleGetBySlug(ctx, projects.GetBySlugInput{Slug: "secret", WorkspaceID: wsID, Workspace: ws})
		requireRestError(t, err, resterrors.NotFound)
	})
}

func Test_Resource_HandleGetBoardBySlug(t *testing.T) {
	wsID, pid := types.NewIDV7Random(), types.NewIDV7Random()
	member := boardCaller{id: types.NewIDV7Random()}

	t.Run("any member reads a board by slug", func(t *testing.T) {
		r, m, ws := boardEnv(t, pid, wsID, member)
		bid := types.NewIDV7Random()
		m.projects.On("GetBoardBySlug", mock.Anything, pid, "sprint", mock.Anything).
			Return(projectsPkg.Board{ID: bid, Project: pid, Name: "Sprint", Slug: "sprint"}, nil).Once()

		resp, err := r.HandleGetBoardBySlug(t.Context(), projects.GetBoardBySlugInput{
			ID: pid, Slug: "sprint", WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, member.id),
		})
		require.NoError(t, err)
		out, ok := resp.Response.(projects.BoardOutput)
		require.True(t, ok)
		assert.Equal(t, bid, out.ID)
	})

	t.Run("unknown slug is 404", func(t *testing.T) {
		r, m, ws := boardEnv(t, pid, wsID, member)
		m.projects.On("GetBoardBySlug", mock.Anything, pid, "nope", mock.Anything).
			Return(projectsPkg.Board{}, projectsPkg.ErrNoSuchBoard).Once()

		_, err := r.HandleGetBoardBySlug(t.Context(), projects.GetBoardBySlugInput{
			ID: pid, Slug: "nope", WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, member.id),
		})
		requireRestError(t, err, resterrors.NotFound)
	})
}

func Test_Resource_HandlePatchID_Slug(t *testing.T) {
	wsID, pid, userID := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	newSlug := "renamed"

	setup := func(t *testing.T) (*projects.Resources, *mocks, projects.PatchIDInput) {
		t.Helper()
		r, m := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)
		ws.On("ID").Return(wsID).Maybe()
		ws.On("IsAdmin", mock.Anything, userID).Return(true, nil).Once()
		m.projects.On("Get", mock.Anything, pid).Return(newProjectMock(t, pid, wsID), nil).Once()
		return r, m, projects.PatchIDInput{
			ID: pid, Slug: &newSlug, WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, userID),
		}
	}

	t.Run("the slug is forwarded", func(t *testing.T) {
		r, m, in := setup(t)
		m.projects.On("Update", mock.Anything, pid,
			mock.MatchedBy(func(p projectsPkg.UpdateParams) bool { return p.Slug != nil && *p.Slug == newSlug }),
			mock.Anything,
		).Return(newProjectMock(t, pid, wsID), nil).Once()

		_, err := r.HandlePatchID(t.Context(), in)
		require.NoError(t, err)
	})

	for _, tc := range []struct {
		name string
		err  error
		typ  resterrors.ErrorType
	}{
		{"a used slug is 409", projectsPkg.ErrUsedSlug, resterrors.Conflict},
		{"an invalid slug is 422", projectsPkg.ErrInvalidSlug, resterrors.InvalidRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, m, in := setup(t)
			m.projects.On("Update", mock.Anything, pid, mock.Anything, mock.Anything).Return(nil, tc.err).Once()

			_, err := r.HandlePatchID(t.Context(), in)
			requireRestError(t, err, tc.typ)
		})
	}
}
