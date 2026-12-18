package projects_test

import (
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

// projectAndAdminInput builds the common skeleton for member/admin
// routes: a workspace mock that reports the caller as workspace admin
// (so authorization passes), a project mock attached to that workspace,
// the projects.Get expectation, and the populated MemberInput. Tests
// that exercise the not-admin path should override the workspace
// IsAdmin expectation before calling.
func projectAndAdminInput(
	t *testing.T,
	m *mocks,
	wsID, pid, callerID, targetID types.IDV7,
) projects.MemberInput {
	t.Helper()

	ws := testhelpers.GetTestWorkspace(t)
	ws.On("ID").Return(wsID).Maybe()
	ws.On("IsAdmin", mock.Anything, callerID).Return(true, nil).Maybe()

	p := newProjectMock(t, pid, wsID)
	m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()

	in := projects.MemberInput{ID: pid, UserID: targetID,
		WorkspaceID: wsID,
		Workspace:   ws,
		User:        testhelpers.GetTestUser(t, callerID)}
	return in
}

func Test_Resource_HandlePutMember(t *testing.T) {
	wsID := types.NewIDV7Random()
	pid := types.NewIDV7Random()
	callerID := types.NewIDV7Random()
	targetID := types.NewIDV7Random()

	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)

		in := projectAndAdminInput(t, m, wsID, pid, callerID, targetID)
		m.projects.On("AddMember",
			mock.Anything, pid, targetID, false, mock.Anything,
		).Return(nil).Once()

		_, err := r.HandlePutMember(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("forbidden when not project nor workspace admin", func(t *testing.T) {
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)
		ws.On("ID").Return(wsID).Maybe()
		ws.On("IsAdmin", mock.Anything, callerID).Return(false, nil).Once()

		p := projectsMocks.NewProject(t)
		p.On("ArchivedAt").Return((*time.Time)(nil)).Maybe()
		p.On("ID").Return(pid).Maybe()
		p.On("Workspace").Return(wsID).Maybe()
		p.On("IsAdmin", mock.Anything, callerID).Return(false, nil).Once()
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()

		in := projects.MemberInput{ID: pid, UserID: targetID,
			WorkspaceID: wsID,
			Workspace:   ws,
			User:        testhelpers.GetTestUser(t, callerID)}

		_, err := r.HandlePutMember(t.Context(), in)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Forbidden, restErr.Type)
	})

	t.Run("AddMember error returns 500", func(t *testing.T) {
		r, m := getInstance(t)

		in := projectAndAdminInput(t, m, wsID, pid, callerID, targetID)
		m.projects.On("AddMember", mock.Anything, pid, targetID, false, mock.Anything).
			Return(assert.AnError).Once()

		_, err := r.HandlePutMember(t.Context(), in)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Server, restErr.Type)
	})
}

func Test_Resource_HandleDeleteMember(t *testing.T) {
	wsID := types.NewIDV7Random()
	pid := types.NewIDV7Random()
	callerID := types.NewIDV7Random()
	targetID := types.NewIDV7Random()

	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)

		in := projectAndAdminInput(t, m, wsID, pid, callerID, targetID)
		m.projects.On("RemoveMember",
			mock.Anything, pid, targetID, mock.Anything,
		).Return(nil).Once()

		_, err := r.HandleDeleteMember(t.Context(), in)
		require.NoError(t, err)
	})
}

func Test_Resource_HandlePutAdmin(t *testing.T) {
	wsID := types.NewIDV7Random()
	pid := types.NewIDV7Random()
	callerID := types.NewIDV7Random()
	targetID := types.NewIDV7Random()

	t.Run("happy path: target is member, gets promoted", func(t *testing.T) {
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)
		ws.On("ID").Return(wsID).Maybe()
		ws.On("IsAdmin", mock.Anything, callerID).Return(true, nil).Maybe()

		p := projectsMocks.NewProject(t)
		p.On("ArchivedAt").Return((*time.Time)(nil)).Maybe()
		p.On("ID").Return(pid).Maybe()
		p.On("Workspace").Return(wsID).Maybe()
		p.On("IsMember", mock.Anything, targetID).Return(true, nil).Once()
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()
		m.projects.On("SetAdmin", mock.Anything, pid, targetID, mock.Anything).
			Return(nil).Once()

		in := projects.MemberInput{ID: pid, UserID: targetID,
			WorkspaceID: wsID,
			Workspace:   ws,
			User:        testhelpers.GetTestUser(t, callerID)}

		_, err := r.HandlePutAdmin(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("target is not a member returns 422", func(t *testing.T) {
		// Promoting a non-member to admin makes no sense — the handler
		// reports it as an InvalidRequest rather than silently inserting
		// or rejecting downstream at the SQL layer.
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)
		ws.On("ID").Return(wsID).Maybe()
		ws.On("IsAdmin", mock.Anything, callerID).Return(true, nil).Maybe()

		p := projectsMocks.NewProject(t)
		p.On("ArchivedAt").Return((*time.Time)(nil)).Maybe()
		p.On("ID").Return(pid).Maybe()
		p.On("Workspace").Return(wsID).Maybe()
		p.On("IsMember", mock.Anything, targetID).Return(false, nil).Once()
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()

		in := projects.MemberInput{ID: pid, UserID: targetID,
			WorkspaceID: wsID,
			Workspace:   ws,
			User:        testhelpers.GetTestUser(t, callerID)}

		_, err := r.HandlePutAdmin(t.Context(), in)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})
}

func Test_Resource_HandleDeleteAdmin(t *testing.T) {
	wsID := types.NewIDV7Random()
	pid := types.NewIDV7Random()
	callerID := types.NewIDV7Random()
	targetID := types.NewIDV7Random()

	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)

		in := projectAndAdminInput(t, m, wsID, pid, callerID, targetID)
		m.projects.On("UnsetAdmin",
			mock.Anything, pid, targetID, mock.Anything,
		).Return(nil).Once()

		_, err := r.HandleDeleteAdmin(t.Context(), in)
		require.NoError(t, err)
	})
}
