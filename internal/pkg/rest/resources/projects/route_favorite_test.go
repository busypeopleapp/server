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
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandleFavorite(t *testing.T) {
	ws, user, pid := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	in := projects.FavoriteInput{ID: pid}
	in.WorkspaceID, in.User = ws, testhelpers.GetTestUser(t, user)

	t.Run("adds and removes", func(t *testing.T) {
		r, m := getInstance(t)
		m.projects.On("Get", mock.Anything, pid).Return(newProjectMock(t, pid, ws), nil).Twice()
		m.projects.On("AddFavorite", mock.Anything, pid, user).Return(nil).Once()
		m.projects.On("RemoveFavorite", mock.Anything, pid, user).Return(nil).Once()

		_, err := r.HandlePutFavorite(t.Context(), in)
		require.NoError(t, err)
		_, err = r.HandleDeleteFavorite(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("a project of another workspace is missing", func(t *testing.T) {
		r, m := getInstance(t)
		m.projects.On("Get", mock.Anything, pid).Return(newProjectMock(t, pid, types.NewIDV7Random()), nil).Once()

		_, err := r.HandlePutFavorite(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	for err, want := range map[error]resterrors.ErrorType{
		projectsPkg.ErrNoSuchProject:         resterrors.NotFound,
		projectsPkg.ErrNotProjectMember:      resterrors.Forbidden,
		projectsPkg.ErrProjectArchived:       resterrors.ProjectArchived,
		projectsPkg.ErrFavoritesLimitReached: resterrors.ProjectFavoritesLimitReached,
		assert.AnError:                       resterrors.Server,
	} {
		t.Run(err.Error(), func(t *testing.T) {
			r, m := getInstance(t)
			m.projects.On("Get", mock.Anything, pid).Return(newProjectMock(t, pid, ws), nil).Once()
			m.projects.On("AddFavorite", mock.Anything, pid, user).Return(err).Once()

			_, errPut := r.HandlePutFavorite(t.Context(), in)
			var restErr *resterrors.Error
			require.ErrorAs(t, errPut, &restErr)
			assert.Equal(t, want, restErr.Type)
		})
	}
}
