package projects_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/resources/projects"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
)

func Test_Resource_HandleArchive(t *testing.T) {
	wsID, pid, userID := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	input := func(t *testing.T, admin bool) projects.ArchiveInput {
		ws := testhelpers.GetTestWorkspace(t)
		ws.On("ID").Return(wsID).Maybe()
		ws.On("IsAdmin", mock.Anything, userID).Return(admin, nil).Once()
		return projects.ArchiveInput{
			ID:          pid,
			WorkspaceID: wsID,
			Workspace:   ws,
			User:        testhelpers.GetTestUser(t, userID),
		}
	}

	for name, archived := range map[string]bool{"archive": true, "unarchive": false} {
		t.Run(name+" by a workspace admin, even when archived", func(t *testing.T) {
			r, m := getInstance(t)
			src := projectsMocks.NewProject(t)
			src.On("ArchivedAt").Return(new(time.Now())).Maybe()
			src.On("Workspace").Return(wsID).Maybe()
			m.projects.On("Get", mock.Anything, pid).Return(src, nil).Once()
			m.projects.On("SetArchived", mock.Anything, pid, archived, &userID).
				Return(newProjectMock(t, pid, wsID), nil).Once()

			handle := r.HandleUnarchive
			if archived {
				handle = r.HandleArchive
			}
			resp, err := handle(t.Context(), input(t, true))
			require.NoError(t, err)
			assert.Equal(t, http.StatusOK, resp.StatusCode)
		})
	}

	t.Run("a member who is not a project admin cannot archive", func(t *testing.T) {
		r, m := getInstance(t)
		src := projectsMocks.NewProject(t)
		src.On("Workspace").Return(wsID).Maybe()
		src.On("IsAdmin", mock.Anything, userID).Return(false, nil).Once()
		m.projects.On("Get", mock.Anything, pid).Return(src, nil).Once()

		_, err := r.HandleArchive(t.Context(), input(t, false))
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Forbidden, restErr.Type)
	})
}

func Test_Resource_ArchivedProjectIsReadOnly(t *testing.T) {
	wsID, pid, userID := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	r, m := getInstance(t)
	ws := testhelpers.GetTestWorkspace(t)
	ws.On("ID").Return(wsID).Maybe()
	ws.On("IsAdmin", mock.Anything, userID).Return(true, nil).Once()
	src := projectsMocks.NewProject(t)
	src.On("ArchivedAt").Return(new(time.Now())).Maybe()
	src.On("Workspace").Return(wsID).Maybe()
	m.projects.On("Get", mock.Anything, pid).Return(src, nil).Once()

	_, err := r.HandlePatchID(t.Context(), projects.PatchIDInput{
		ID: pid, Name: "Renamed", WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, userID),
	})
	var restErr *resterrors.Error
	require.ErrorAs(t, err, &restErr)
	assert.Equal(t, resterrors.ProjectArchived, restErr.Type)
}
