package workspaces_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_HandleGetMembers(t *testing.T) {
	wsID := types.NewIDV7Random()

	t.Run("happy path no filters", func(t *testing.T) {
		r, m := getInstance(t)

		now := time.Now().UTC()
		members := []wsPkg.WorkspaceMember{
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

		m.ws.On("SearchMembers",
			mock.Anything,
			mock.MatchedBy(func(p wsPkg.SearchMembersParams) bool {
				return p.Workspace == wsID &&
					p.Text == nil &&
					p.Email == nil &&
					!p.AdminOnly
			}),
			mock.Anything,
		).Return(members, int64(2), nil).Once()

		in := workspaces.GetMembersInput{
			WorkspaceID: wsID}

		resp, err := r.HandleGetMembers(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(workspaces.WorkspaceMembersOutput)
		require.True(t, ok)
		require.Len(t, out.List, 2)
		assert.Equal(t, "Alice", out.List[0].FirstName)
		assert.True(t, out.List[0].IsAdmin)
	})

	t.Run("text and email forwarded", func(t *testing.T) {
		// Both filters are reduced to pointer-or-nil at the handler
		// boundary so the domain layer only receives them when set.
		r, m := getInstance(t)

		m.ws.On("SearchMembers",
			mock.Anything,
			mock.MatchedBy(func(p wsPkg.SearchMembersParams) bool {
				return p.Text != nil && *p.Text == "ali" &&
					p.Email != nil && *p.Email == "alice@example.com"
			}),
			mock.Anything,
		).Return([]wsPkg.WorkspaceMember{}, int64(0), nil).Once()

		in := workspaces.GetMembersInput{
			Text:  "ali",
			Email: "alice@example.com",

			WorkspaceID: wsID}

		_, err := r.HandleGetMembers(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("admin-only flag forwarded", func(t *testing.T) {
		r, m := getInstance(t)

		m.ws.On("SearchMembers",
			mock.Anything,
			mock.MatchedBy(func(p wsPkg.SearchMembersParams) bool { return p.AdminOnly }),
			mock.Anything,
		).Return([]wsPkg.WorkspaceMember{}, int64(0), nil).Once()

		in := workspaces.GetMembersInput{Admin: true,
			WorkspaceID: wsID}

		_, err := r.HandleGetMembers(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("the bots that join calls, none while integrations are off", func(t *testing.T) {
		r, m := getInstance(t)
		in := workspaces.GetMembersInput{WorkspaceID: wsID, CanJoinCalls: true}
		m.integrations.On("Availability", mock.Anything, wsID).Return(nil).Once()
		m.ws.On("SearchMembers", mock.Anything, mock.MatchedBy(func(p wsPkg.SearchMembersParams) bool {
			return p.CallBots
		})).Return([]wsPkg.WorkspaceMember{}, int64(0), nil).Once()
		_, err := r.HandleGetMembers(t.Context(), in)
		require.NoError(t, err)

		m.integrations.On("Availability", mock.Anything, wsID).Return(&integrations.UnavailableError{}).Once()
		resp, err := r.HandleGetMembers(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(workspaces.WorkspaceMembersOutput)
		require.True(t, ok)
		assert.Empty(t, out.List)

		m.integrations.On("Availability", mock.Anything, wsID).Return(db.ErrDB).Once()
		_, err = r.HandleGetMembers(t.Context(), in)
		require.ErrorIs(t, err, db.ErrDB)
	})

	t.Run("domain error bubbles wrapped", func(t *testing.T) {
		r, m := getInstance(t)

		m.ws.On("SearchMembers", mock.Anything, mock.Anything, mock.Anything).
			Return(nil, int64(0), db.ErrDB).Once()

		in := workspaces.GetMembersInput{
			WorkspaceID: wsID}

		_, err := r.HandleGetMembers(t.Context(), in)
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to search workspace members")
	})
}

func Test_Resource_HandleGetMembers_Exclusions(t *testing.T) {
	r, m := getInstance(t)
	wsID, group, project, chat := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	excluded := []types.IDV7{types.NewIDV7Random(), types.NewIDV7Random()}

	m.ws.On("SearchMembers", mock.Anything, mock.MatchedBy(func(p wsPkg.SearchMembersParams) bool {
		return *p.NotInGroup == group && *p.NotInProject == project && *p.NotInChat == chat &&
			len(p.Exclude) == 2 && p.Exclude[0] == excluded[0]
	})).Return([]wsPkg.WorkspaceMember{}, int64(0), nil).Once()

	_, err := r.HandleGetMembers(t.Context(), workspaces.GetMembersInput{
		WorkspaceID:  wsID,
		NotInGroup:   types.NewNullIDV7FromIDV7(&group),
		NotInProject: types.NewNullIDV7FromIDV7(&project),
		NotInChat:    types.NewNullIDV7FromIDV7(&chat),
		Exclude:      excluded,
	})
	require.NoError(t, err)
}
