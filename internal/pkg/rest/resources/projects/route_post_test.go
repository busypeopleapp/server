package projects_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resources/projects"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_HandlePost(t *testing.T) {
	wsID := types.NewIDV7Random()

	t.Run("happy path forwards Name/Workspace/Icon", func(t *testing.T) {
		r, m := getInstance(t)

		pid := types.NewIDV7Random()
		p := newProjectMock(t, pid, wsID)

		m.projects.On("Create",
			mock.Anything,
			mock.MatchedBy(func(p projectsPkg.CreateParams) bool {
				return p.Name == "Plan" &&
					p.Workspace == wsID &&
					p.LucideIcon == "rocket" &&
					len(p.Admins) == 0 &&
					len(p.Members) == 0
			}),
			mock.Anything,
		).Return(p, nil).Once()

		in := projects.PostInput{
			Name:       "Plan",
			LucideIcon: "rocket",

			WorkspaceID: wsID}

		resp, err := r.HandlePost(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)

		out, ok := resp.Response.(projects.ProjectOutput)
		require.True(t, ok)
		assert.Equal(t, pid, out.ID)
	})

	t.Run("forwards the group and the caller to check", func(t *testing.T) {
		r, m := getInstance(t)
		pid, group := types.NewIDV7Random(), types.NewIDV7Random()
		m.projects.On("Create",
			mock.Anything,
			mock.MatchedBy(func(cp projectsPkg.CreateParams) bool {
				return cp.Group != nil && *cp.Group == group && cp.Creator != nil
			}),
			mock.Anything,
		).Return(newProjectMock(t, pid, wsID), nil).Once()

		_, err := r.HandlePost(t.Context(), projects.PostInput{Name: "Plan", Group: &group, WorkspaceID: wsID})
		require.NoError(t, err)
	})

	t.Run("forwards the language of the request", func(t *testing.T) {
		r, m := getInstance(t)
		m.projects.On("Create",
			mock.Anything,
			mock.MatchedBy(func(cp projectsPkg.CreateParams) bool {
				return cp.Locale != nil && cp.Locale.Code() == repository.LocaleFrFR
			}),
			mock.Anything,
		).Return(newProjectMock(t, types.NewIDV7Random(), wsID), nil).Once()

		ctx := locale.WithID(t.Context(), repository.LocaleFrFR)
		_, err := r.HandlePost(ctx, projects.PostInput{Name: "Plan", WorkspaceID: wsID})
		require.NoError(t, err)
	})

	t.Run("refusals of the creator", func(t *testing.T) {
		for domainErr, kind := range map[error]resterrors.ErrorType{
			projectsPkg.ErrNotWorkspaceAdmin: resterrors.Forbidden,
			projectsPkg.ErrNotGroupAdmin:     resterrors.Forbidden,
			projectsPkg.ErrNoSuchGroup:       resterrors.NotFound,
		} {
			r, m := getInstance(t)
			m.projects.On("Create", mock.Anything, mock.Anything, mock.Anything).Return(nil, domainErr).Once()

			_, err := r.HandlePost(t.Context(), projects.PostInput{Name: "Plan", WorkspaceID: wsID})
			var restErr *resterrors.Error
			require.ErrorAs(t, err, &restErr, domainErr.Error())
			assert.Equal(t, kind, restErr.Type, domainErr.Error())
		}
	})

	t.Run("forwards admins and members", func(t *testing.T) {
		r, m := getInstance(t)

		pid := types.NewIDV7Random()
		adminA := types.NewIDV7Random()
		memberA := types.NewIDV7Random()
		p := newProjectMock(t, pid, wsID)

		m.projects.On("Create",
			mock.Anything,
			mock.MatchedBy(func(cp projectsPkg.CreateParams) bool {
				return len(cp.Admins) == 1 && cp.Admins[0] == adminA &&
					len(cp.Members) == 1 && cp.Members[0] == memberA
			}),
			mock.Anything,
		).Return(p, nil).Once()

		in := projects.PostInput{
			Name:    "Plan",
			Admins:  []types.IDV7{adminA},
			Members: []types.IDV7{memberA},

			WorkspaceID: wsID}

		_, err := r.HandlePost(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("user listed in both admins and members is rejected", func(t *testing.T) {
		// Contract enforced at the REST layer: the handler must reject
		// payloads where the same user appears in both lists rather
		// than relying on the domain's silent admin-precedence dedup.
		r, _ := getInstance(t)

		dup := types.NewIDV7Random()

		in := projects.PostInput{
			Name:    "Plan",
			Admins:  []types.IDV7{dup},
			Members: []types.IDV7{dup},

			WorkspaceID: wsID}

		_, err := r.HandlePost(t.Context(), in)
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		// The conflicting ID is in the error details for the client to
		// show in its UI.
		require.NotEmpty(t, restErr.Details)
		assert.Contains(t, restErr.Details[0], dup.String())
	})

	t.Run("invalid name maps to 422", func(t *testing.T) {
		r, m := getInstance(t)

		m.projects.On("Create", mock.Anything, mock.Anything, mock.Anything).
			Return(nil, projectsPkg.ErrInvalidName).Once()

		in := projects.PostInput{Name: "Plan",
			WorkspaceID: wsID}

		_, err := r.HandlePost(t.Context(), in)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})

	t.Run("used name maps to 409", func(t *testing.T) {
		r, m := getInstance(t)

		m.projects.On("Create", mock.Anything, mock.Anything, mock.Anything).
			Return(nil, projectsPkg.ErrUsedName).Once()

		in := projects.PostInput{Name: "Plan",
			WorkspaceID: wsID}

		_, err := r.HandlePost(t.Context(), in)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Conflict, restErr.Type)
	})

	t.Run("invalid initial user maps to 422 with field error", func(t *testing.T) {
		r, m := getInstance(t)

		m.projects.On("Create", mock.Anything, mock.Anything, mock.Anything).
			Return(nil, projectsPkg.ErrInvalidUser).Once()

		in := projects.PostInput{
			Name:   "Plan",
			Admins: []types.IDV7{types.NewIDV7Random()},

			WorkspaceID: wsID}

		_, err := r.HandlePost(t.Context(), in)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})

	t.Run("quota error maps to 403 quota", func(t *testing.T) {
		r, m := getInstance(t)

		m.projects.On("Create", mock.Anything, mock.Anything, mock.Anything).
			Return(nil, projectsPkg.ErrQuota).Once()

		in := projects.PostInput{Name: "Plan",
			WorkspaceID: wsID}

		_, err := r.HandlePost(t.Context(), in)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.PlanQuota, restErr.Type)
	})

	t.Run("invalid workspace maps to 404", func(t *testing.T) {
		r, m := getInstance(t)

		m.projects.On("Create", mock.Anything, mock.Anything, mock.Anything).
			Return(nil, projectsPkg.ErrInvalidWorkspace).Once()

		in := projects.PostInput{Name: "Plan",
			WorkspaceID: wsID}

		_, err := r.HandlePost(t.Context(), in)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("unexpected error maps to 500", func(t *testing.T) {
		r, m := getInstance(t)

		m.projects.On("Create", mock.Anything, mock.Anything, mock.Anything).
			Return(nil, assert.AnError).Once()

		in := projects.PostInput{Name: "Plan",
			WorkspaceID: wsID}

		_, err := r.HandlePost(t.Context(), in)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Server, restErr.Type)
	})
}
