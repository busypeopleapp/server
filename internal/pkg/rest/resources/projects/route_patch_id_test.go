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
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
)

func Test_Resource_HandlePatchID(t *testing.T) {
	wsID := types.NewIDV7Random()
	pid := types.NewIDV7Random()
	userID := types.NewIDV7Random()

	t.Run("happy path workspace admin", func(t *testing.T) {
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)
		ws.On("ID").Return(wsID).Maybe()
		ws.On("IsAdmin", mock.Anything, userID).Return(true, nil).Once()

		// Source project (already in target workspace).
		src := newProjectMock(t, pid, wsID)
		// Updated project — distinct mock so the call ordering between
		// `Get` and `Update` is unambiguous.
		updated := newProjectMock(t, pid, wsID)

		m.projects.On("Get", mock.Anything, pid).Return(src, nil).Once()
		newName := "Renamed"
		m.projects.On("Update",
			mock.Anything,
			pid,
			mock.MatchedBy(func(p projectsPkg.UpdateParams) bool {
				return p.Name != nil && *p.Name == newName && p.LucideIcon == nil
			}),
			mock.Anything,
		).Return(updated, nil).Once()

		in := projects.PatchIDInput{
			ID:   pid,
			Name: newName,

			WorkspaceID: wsID,
			Workspace:   ws,
			User:        testhelpers.GetTestUser(t, userID)}

		resp, err := r.HandlePatchID(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("project admin is allowed when workspace admin check fails", func(t *testing.T) {
		// `requireProjectOrWorkspaceAdmin` falls back to a project-level
		// admin check when the user isn't a workspace admin. The patch
		// must succeed in that case.
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)
		ws.On("ID").Return(wsID).Maybe()
		ws.On("IsAdmin", mock.Anything, userID).Return(false, nil).Once()

		src := projectsMocks.NewProject(t)
		src.On("ArchivedAt").Return((*time.Time)(nil)).Maybe()
		src.On("ID").Return(pid).Maybe()
		src.On("Workspace").Return(wsID).Maybe()
		src.On("IsAdmin", mock.Anything, userID).Return(true, nil).Once()
		updated := newProjectMock(t, pid, wsID)

		m.projects.On("Get", mock.Anything, pid).Return(src, nil).Once()
		m.projects.On("Update", mock.Anything, pid, mock.Anything, mock.Anything).
			Return(updated, nil).Once()

		in := projects.PatchIDInput{ID: pid,
			WorkspaceID: wsID,
			Workspace:   ws,
			User:        testhelpers.GetTestUser(t, userID)}

		_, err := r.HandlePatchID(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("forbidden when neither workspace nor project admin", func(t *testing.T) {
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)
		ws.On("ID").Return(wsID).Maybe()
		ws.On("IsAdmin", mock.Anything, userID).Return(false, nil).Once()

		src := projectsMocks.NewProject(t)
		src.On("ArchivedAt").Return((*time.Time)(nil)).Maybe()
		src.On("ID").Return(pid).Maybe()
		src.On("Workspace").Return(wsID).Maybe()
		src.On("IsAdmin", mock.Anything, userID).Return(false, nil).Once()

		m.projects.On("Get", mock.Anything, pid).Return(src, nil).Once()

		in := projects.PatchIDInput{ID: pid,
			WorkspaceID: wsID,
			Workspace:   ws,
			User:        testhelpers.GetTestUser(t, userID)}

		_, err := r.HandlePatchID(t.Context(), in)
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Forbidden, restErr.Type)
	})

	t.Run("project from another workspace returns 404", func(t *testing.T) {
		r, m := getInstance(t)

		otherWS := types.NewIDV7Random()
		src := newProjectMock(t, pid, otherWS)
		m.projects.On("Get", mock.Anything, pid).Return(src, nil).Once()

		in := projects.PatchIDInput{ID: pid,
			WorkspaceID: wsID,
			User:        testhelpers.GetTestUser(t, userID)}

		_, err := r.HandlePatchID(t.Context(), in)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("name conflict surfaces 409", func(t *testing.T) {
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)
		ws.On("ID").Return(wsID).Maybe()
		ws.On("IsAdmin", mock.Anything, userID).Return(true, nil).Once()

		src := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(src, nil).Once()
		m.projects.On("Update", mock.Anything, pid, mock.Anything, mock.Anything).
			Return(nil, projectsPkg.ErrUsedName).Once()

		newName := "Renamed"
		in := projects.PatchIDInput{ID: pid, Name: newName,
			WorkspaceID: wsID,
			Workspace:   ws,
			User:        testhelpers.GetTestUser(t, userID)}

		_, err := r.HandlePatchID(t.Context(), in)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Conflict, restErr.Type)
	})

	t.Run("LucideIcon empty pointer forwards as set-empty", func(t *testing.T) {
		// PatchIDInput.LucideIcon is `*string` so callers can omit
		// (nil = leave alone) vs send an explicit empty string (clear).
		// Verify the explicit-empty path forwards through unchanged.
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)
		ws.On("ID").Return(wsID).Maybe()
		ws.On("IsAdmin", mock.Anything, userID).Return(true, nil).Once()

		src := newProjectMock(t, pid, wsID)
		updated := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(src, nil).Once()
		m.projects.On("Update",
			mock.Anything,
			pid,
			mock.MatchedBy(func(p projectsPkg.UpdateParams) bool {
				return p.LucideIcon != nil && *p.LucideIcon == ""
			}),
			mock.Anything,
		).Return(updated, nil).Once()

		empty := ""
		in := projects.PatchIDInput{ID: pid, LucideIcon: &empty,
			WorkspaceID: wsID,
			Workspace:   ws,
			User:        testhelpers.GetTestUser(t, userID)}

		_, err := r.HandlePatchID(t.Context(), in)
		require.NoError(t, err)
	})
}
