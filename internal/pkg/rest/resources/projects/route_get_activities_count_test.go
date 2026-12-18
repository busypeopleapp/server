package projects_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resources/projects"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_HandleGetActivitiesCount(t *testing.T) {
	wsID := types.NewIDV7Random()
	pid := types.NewIDV7Random()

	t.Run("happy path no filters", func(t *testing.T) {
		r, m := getInstance(t)

		p := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()
		m.projects.On("CountActivities",
			mock.Anything,
			projectsPkg.CountActivitiesParams{Project: pid},
			mock.Anything,
		).Return(int64(7), nil).Once()

		resp, err := r.HandleGetActivitiesCount(t.Context(), projects.GetActivitiesCountInput{
			ID:          pid,
			WorkspaceID: wsID,
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		out, ok := resp.Response.(projects.ProjectActivitiesCountOutput)
		require.True(t, ok)
		assert.Equal(t, uint64(7), out.Count)
	})

	t.Run("every filter forwarded", func(t *testing.T) {
		r, m := getInstance(t)

		p := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()

		sinceID := types.NewIDV7Random()
		subjectID := types.NewIDV7Random()
		sinceDate := time.Date(2026, 11, 1, 8, 30, 0, 0, time.UTC)
		m.projects.On("CountActivities",
			mock.Anything,
			mock.MatchedBy(func(p projectsPkg.CountActivitiesParams) bool {
				return p.Project == pid &&
					p.Subject != nil && *p.Subject == repository.ProjectActivitySubjectMilestone &&
					p.SubjectID != nil && *p.SubjectID == subjectID &&
					p.Since != nil && *p.Since == sinceID &&
					p.SinceDate != nil && p.SinceDate.Equal(sinceDate)
			}),
			mock.Anything,
		).Return(int64(0), nil).Once()

		_, err := r.HandleGetActivitiesCount(t.Context(), projects.GetActivitiesCountInput{
			ID:          pid,
			Subject:     "milestone",
			SubjectID:   types.NewNullIDV7FromIDV7(&subjectID),
			Since:       types.NewNullIDV7FromIDV7(&sinceID),
			SinceDate:   &sinceDate,
			WorkspaceID: wsID,
		})
		require.NoError(t, err)
	})

	t.Run("subject_id without subject takes all the entity's subjects", func(t *testing.T) {
		r, m := getInstance(t)

		p := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()

		subjectID := types.NewIDV7Random()
		m.projects.On("CountActivities",
			mock.Anything,
			mock.MatchedBy(func(p projectsPkg.CountActivitiesParams) bool {
				return p.Subject == nil && p.SubjectID != nil && *p.SubjectID == subjectID
			}),
			mock.Anything,
		).Return(int64(0), nil).Once()
		_, err := r.HandleGetActivitiesCount(t.Context(), projects.GetActivitiesCountInput{
			ID:          pid,
			SubjectID:   types.NewNullIDV7FromIDV7(&subjectID),
			WorkspaceID: wsID,
		})
		require.NoError(t, err)
	})

	t.Run("invalid subject is rejected", func(t *testing.T) {
		r, m := getInstance(t)

		p := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()

		_, err := r.HandleGetActivitiesCount(t.Context(), projects.GetActivitiesCountInput{
			ID:          pid,
			Subject:     "bogus",
			WorkspaceID: wsID,
		})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})

	t.Run("project from another workspace is hidden behind 404", func(t *testing.T) {
		r, m := getInstance(t)

		p := newProjectMock(t, pid, types.NewIDV7Random())
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()

		_, err := r.HandleGetActivitiesCount(t.Context(), projects.GetActivitiesCountInput{
			ID:          pid,
			WorkspaceID: wsID,
		})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("domain error bubbles wrapped", func(t *testing.T) {
		r, m := getInstance(t)

		p := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()
		m.projects.On("CountActivities", mock.Anything, mock.Anything, mock.Anything).
			Return(int64(0), db.ErrDB).Once()

		_, err := r.HandleGetActivitiesCount(t.Context(), projects.GetActivitiesCountInput{
			ID:          pid,
			WorkspaceID: wsID,
		})
		require.ErrorContains(t, err, "failed to count project activities")
	})
}

func Test_ProjectActivitiesCountOutput_Zero(t *testing.T) {
	// A project without activity counts 0: the output must still pass the
	// server's output validation, or the route answers 500.
	require.NoError(t, rest.Validator.Struct(projects.ProjectActivitiesCountOutput{}))
}
