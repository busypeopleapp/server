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

func Test_Resource_HandleGetActivities(t *testing.T) {
	wsID := types.NewIDV7Random()
	pid := types.NewIDV7Random()
	parentID := types.NewIDV7Random()

	t.Run("happy path no filters", func(t *testing.T) {
		r, m := getInstance(t)

		p := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()

		now := time.Now().UTC()
		activities := []projectsPkg.Activity{
			{
				ID:        types.NewIDV7Random(),
				User:      types.NewNullIDV7Random(),
				Project:   pid,
				Subject:   repository.ProjectActivitySubjectTask,
				SubjectID: types.NewIDV7Random(),
				Action:    repository.ProjectActivityActionCreate,
				CreatedAt: now,
			},
			{
				ID:        types.NewIDV7Random(),
				User:      types.NewNullIDV7Random(),
				Project:   pid,
				Subject:   repository.ProjectActivitySubjectSubTask,
				SubjectID: types.NewIDV7Random(),
				Action:    repository.ProjectActivityActionUpdate,
				Details:   new(projectsPkg.ActivityDetailParent),
				Parent:    &projectsPkg.ActivityParent{ID: parentID, Number: new(int64(120)), Name: new("Ship it")},
				CreatedAt: now,
			},
		}

		m.projects.On("ListActivities",
			mock.Anything,
			mock.MatchedBy(func(p projectsPkg.ListActivitiesParams) bool {
				return p.Project == pid && p.Subject == nil && p.SubjectID == nil && p.Since == nil &&
					p.SinceDate == nil
			}),
			mock.Anything,
		).Return(activities, int64(1), nil).Once()

		in := projects.GetActivitiesInput{ID: pid,
			WorkspaceID: wsID}

		resp, err := r.HandleGetActivities(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(projects.ProjectActivitiesOutput)
		require.True(t, ok)
		require.Len(t, out.List, 2)
		assert.Equal(t, "task", out.List[0].Subject)
		assert.Equal(t, "create", out.List[0].Action)
		assert.Nil(t, out.List[0].Parent)
		assert.Equal(t, &projects.ActivityParentOutput{
			ID: parentID, Number: new(int64(120)), Name: new("Ship it"),
		}, out.List[1].Parent)
		require.NoError(t, rest.Validator.Struct(out))
	})

	t.Run("subject + subject_id + since + since_date forwarded", func(t *testing.T) {
		r, m := getInstance(t)

		p := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()

		sinceID := types.NewIDV7Random()
		sinceDate := time.Date(2026, 11, 1, 8, 30, 0, 0, time.UTC)
		subjectID := types.NewIDV7Random()
		m.projects.On("ListActivities",
			mock.Anything,
			mock.MatchedBy(func(p projectsPkg.ListActivitiesParams) bool {
				return p.Subject != nil && *p.Subject == repository.ProjectActivitySubjectMilestone &&
					p.SubjectID != nil && *p.SubjectID == subjectID &&
					p.Since != nil && *p.Since == sinceID &&
					p.SinceDate != nil && p.SinceDate.Equal(sinceDate)
			}),
			mock.Anything,
		).Return([]projectsPkg.Activity{}, int64(0), nil).Once()

		in := projects.GetActivitiesInput{
			ID:        pid,
			Subject:   "milestone",
			SubjectID: types.NewNullIDV7FromIDV7(&subjectID),
			Since:     types.NewNullIDV7FromIDV7(&sinceID),
			SinceDate: &sinceDate,

			WorkspaceID: wsID}

		_, err := r.HandleGetActivities(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("subject_id without subject takes all the entity's subjects", func(t *testing.T) {
		// A task moved under a parent, or out of one, has both task and
		// sub_task activities: subject_id alone reads them all.
		r, m := getInstance(t)

		p := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()

		subjectID := types.NewIDV7Random()
		m.projects.On("ListActivities",
			mock.Anything,
			mock.MatchedBy(func(p projectsPkg.ListActivitiesParams) bool {
				return p.Subject == nil && p.SubjectID != nil && *p.SubjectID == subjectID
			}),
			mock.Anything,
		).Return([]projectsPkg.Activity{}, int64(0), nil).Once()
		in := projects.GetActivitiesInput{
			ID:        pid,
			SubjectID: types.NewNullIDV7FromIDV7(&subjectID),

			WorkspaceID: wsID}

		_, err := r.HandleGetActivities(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("invalid subject is rejected as 400", func(t *testing.T) {
		// Unknown enum value must surface as a client error rather than
		// silently filtering to nothing — that would be a confusing UX.
		r, m := getInstance(t)

		p := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()

		in := projects.GetActivitiesInput{ID: pid, Subject: "bogus",
			WorkspaceID: wsID}

		_, err := r.HandleGetActivities(t.Context(), in)
		require.Error(t, err)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})

	t.Run("project from another workspace is hidden behind 404", func(t *testing.T) {
		r, m := getInstance(t)

		otherWS := types.NewIDV7Random()
		p := newProjectMock(t, pid, otherWS)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()

		in := projects.GetActivitiesInput{ID: pid,
			WorkspaceID: wsID}

		_, err := r.HandleGetActivities(t.Context(), in)
		require.Error(t, err)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("missing project returns 404", func(t *testing.T) {
		r, m := getInstance(t)

		m.projects.On("Get", mock.Anything, pid).
			Return(nil, projectsPkg.ErrNoSuchProject).Once()

		in := projects.GetActivitiesInput{ID: pid,
			WorkspaceID: wsID}

		_, err := r.HandleGetActivities(t.Context(), in)
		require.Error(t, err)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("domain error bubbles wrapped", func(t *testing.T) {
		r, m := getInstance(t)

		p := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()
		m.projects.On("ListActivities", mock.Anything, mock.Anything, mock.Anything).
			Return(nil, int64(0), db.ErrDB).Once()

		in := projects.GetActivitiesInput{ID: pid,
			WorkspaceID: wsID}

		_, err := r.HandleGetActivities(t.Context(), in)
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to list project activities")
	})
}
