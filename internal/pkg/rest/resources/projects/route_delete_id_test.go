package projects_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/projects"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_HandleDeleteID(t *testing.T) {
	wsID := types.NewIDV7Random()
	pid := types.NewIDV7Random()

	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)

		p := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()
		m.projects.On("Delete", mock.Anything, pid, mock.Anything, mock.Anything).
			Return(nil).Once()

		in := projects.DeleteIDInput{ID: pid,
			WorkspaceID: wsID}

		_, err := r.HandleDeleteID(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("not found maps to 404", func(t *testing.T) {
		r, m := getInstance(t)

		m.projects.On("Get", mock.Anything, pid).
			Return(nil, projectsPkg.ErrNoSuchProject).Once()

		in := projects.DeleteIDInput{ID: pid,
			WorkspaceID: wsID}

		_, err := r.HandleDeleteID(t.Context(), in)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("project in another workspace returns 404", func(t *testing.T) {
		r, m := getInstance(t)

		otherWS := types.NewIDV7Random()
		p := newProjectMock(t, pid, otherWS)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()

		in := projects.DeleteIDInput{ID: pid,
			WorkspaceID: wsID}

		_, err := r.HandleDeleteID(t.Context(), in)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("delete error from domain returns 500", func(t *testing.T) {
		r, m := getInstance(t)

		p := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()
		m.projects.On("Delete", mock.Anything, pid, mock.Anything, mock.Anything).
			Return(assert.AnError).Once()

		in := projects.DeleteIDInput{ID: pid,
			WorkspaceID: wsID}

		_, err := r.HandleDeleteID(t.Context(), in)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Server, restErr.Type)
	})
}
