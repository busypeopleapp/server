package projects_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/projects"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_HandleGetMembers(t *testing.T) {
	wsID := types.NewIDV7Random()
	pid := types.NewIDV7Random()

	t.Run("happy path no filters", func(t *testing.T) {
		r, m := getInstance(t)

		p := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()

		now := time.Now().UTC()
		members := []projectsPkg.ProjectMember{
			{
				UserID:    types.NewIDV7Random(),
				Email:     "alice@example.com",
				IsAdmin:   true,
				Since:     now,
				FirstName: "Alice",
				LastName:  "Anderson",
			},
			{
				UserID:    types.NewIDV7Random(),
				Email:     "bob@example.com",
				Since:     now,
				FirstName: "Bob",
				LastName:  "Brown",
			},
		}

		m.projects.On("SearchMembers",
			mock.Anything,
			mock.MatchedBy(func(p projectsPkg.SearchMembersParams) bool {
				return p.Project == pid &&
					p.Workspace == wsID &&
					p.Text == nil &&
					p.Email == nil &&
					len(p.Users) == 0 &&
					!p.AdminOnly
			}),
			mock.Anything,
		).Return(members, int64(2), nil).Once()

		in := projects.GetMembersInput{ID: pid,
			WorkspaceID: wsID}

		resp, err := r.HandleGetMembers(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(projects.ProjectMembersOutput)
		require.True(t, ok)
		require.Len(t, out.List, 2)
		assert.Equal(t, "Alice", out.List[0].FirstName)
		assert.True(t, out.List[0].IsAdmin)
		assert.False(t, out.List[1].IsAdmin)
	})

	t.Run("text and email forwarded", func(t *testing.T) {
		// Both filters reduce to pointer-or-nil at the handler boundary.
		r, m := getInstance(t)

		p := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()
		m.projects.On("SearchMembers",
			mock.Anything,
			mock.MatchedBy(func(p projectsPkg.SearchMembersParams) bool {
				return p.Text != nil && *p.Text == "ali" &&
					p.Email != nil && *p.Email == "alice@example.com"
			}),
			mock.Anything,
		).Return([]projectsPkg.ProjectMember{}, int64(0), nil).Once()

		in := projects.GetMembersInput{
			ID:    pid,
			Text:  "ali",
			Email: "alice@example.com",

			WorkspaceID: wsID}

		_, err := r.HandleGetMembers(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("admin-only flag forwarded", func(t *testing.T) {
		r, m := getInstance(t)

		p := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()
		m.projects.On("SearchMembers",
			mock.Anything,
			mock.MatchedBy(func(p projectsPkg.SearchMembersParams) bool { return p.AdminOnly }),
			mock.Anything,
		).Return([]projectsPkg.ProjectMember{}, int64(0), nil).Once()

		in := projects.GetMembersInput{ID: pid, Admin: true,
			WorkspaceID: wsID}

		_, err := r.HandleGetMembers(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("user ids forwarded", func(t *testing.T) {
		r, m := getInstance(t)

		userIDs := []types.IDV7{types.NewIDV7Random(), types.NewIDV7Random()}
		p := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()
		m.projects.On("SearchMembers",
			mock.Anything,
			mock.MatchedBy(func(p projectsPkg.SearchMembersParams) bool {
				return assert.ObjectsAreEqual(userIDs, p.Users)
			}),
			mock.Anything,
		).Return([]projectsPkg.ProjectMember{}, int64(0), nil).Once()

		in := projects.GetMembersInput{
			ID:          pid,
			UserIDs:     userIDs,
			WorkspaceID: wsID,
		}

		_, err := r.HandleGetMembers(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("project from another workspace is hidden behind 404", func(t *testing.T) {
		// Cross-workspace isolation: a member-search request scoped to a
		// different workspace must not leak the project's existence.
		r, m := getInstance(t)

		otherWS := types.NewIDV7Random()
		p := newProjectMock(t, pid, otherWS)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()

		in := projects.GetMembersInput{ID: pid,
			WorkspaceID: wsID}

		_, err := r.HandleGetMembers(t.Context(), in)
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("missing project returns 404", func(t *testing.T) {
		r, m := getInstance(t)

		m.projects.On("Get", mock.Anything, pid).
			Return(nil, projectsPkg.ErrNoSuchProject).Once()

		in := projects.GetMembersInput{ID: pid,
			WorkspaceID: wsID}

		_, err := r.HandleGetMembers(t.Context(), in)
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("domain error bubbles wrapped", func(t *testing.T) {
		r, m := getInstance(t)

		p := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil).Once()
		m.projects.On("SearchMembers", mock.Anything, mock.Anything, mock.Anything).
			Return(nil, int64(0), db.ErrDB).Once()

		in := projects.GetMembersInput{ID: pid,
			WorkspaceID: wsID}

		_, err := r.HandleGetMembers(t.Context(), in)
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to search project members")
	})
}
