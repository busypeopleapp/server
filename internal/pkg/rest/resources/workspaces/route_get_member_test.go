package workspaces_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_HandleGetMember(t *testing.T) {
	wsID := types.NewIDV7Random()
	uid := types.NewIDV7Random()

	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)
		now := time.Now().UTC()
		member := wsPkg.WorkspaceMember{
			UserID:    uid,
			Email:     "alice@example.com",
			IsAdmin:   true,
			Since:     now,
			Title:     "Dr",
			FirstName: "Alice",
			LastName:  "Anderson",
			TimeZone:  new("Europe/London"),
		}
		m.ws.EXPECT().GetMember(t.Context(), wsID, uid).Return(member, nil).Once()

		in := workspaces.GetMemberInput{UserID: uid,
			WorkspaceID: wsID}

		resp, err := r.HandleGetMember(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(workspaces.WorkspaceMemberOutput)
		require.True(t, ok)
		assert.Equal(t, uid, out.UserID)
		assert.Equal(t, workspaces.KindPerson, out.Kind)
		assert.Nil(t, out.Bot)
		assert.True(t, out.IsAdmin)
		assert.Equal(t, "Alice", out.FirstName)
		assert.Equal(t, new("Europe/London"), out.TimeZone)
	})

	t.Run("account state and removal", func(t *testing.T) {
		for name, tc := range map[string]struct {
			member  wsPkg.WorkspaceMember
			account string
		}{
			"active":   {wsPkg.WorkspaceMember{HasPassword: true, Active: true}, workspaces.AccountActive},
			"pending":  {wsPkg.WorkspaceMember{}, workspaces.AccountPending},
			"disabled": {wsPkg.WorkspaceMember{HasPassword: true}, workspaces.AccountDisabled},
			"removed":  {wsPkg.WorkspaceMember{HasPassword: true, Active: true, Removed: true}, workspaces.AccountActive},
		} {
			t.Run(name, func(t *testing.T) {
				r, m := getInstance(t)
				tc.member.UserID = uid
				m.ws.EXPECT().GetMember(t.Context(), wsID, uid).Return(tc.member, nil).Once()

				resp, err := r.HandleGetMember(t.Context(), workspaces.GetMemberInput{UserID: uid, WorkspaceID: wsID})
				require.NoError(t, err)
				out, ok := resp.Response.(workspaces.WorkspaceMemberOutput)
				require.True(t, ok)
				assert.Equal(t, tc.account, out.Account)
				assert.Equal(t, tc.member.Removed, out.Removed)
			})
		}
	})

	t.Run("not a member maps to 404", func(t *testing.T) {
		r, m := getInstance(t)
		m.ws.EXPECT().GetMember(t.Context(), wsID, uid).
			Return(wsPkg.WorkspaceMember{}, wsPkg.ErrNotMember).Once()

		in := workspaces.GetMemberInput{UserID: uid,
			WorkspaceID: wsID}

		_, err := r.HandleGetMember(t.Context(), in)
		require.Error(t, err)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("domain error bubbles wrapped", func(t *testing.T) {
		r, m := getInstance(t)
		m.ws.EXPECT().GetMember(t.Context(), wsID, uid).
			Return(wsPkg.WorkspaceMember{}, db.ErrDB).Once()

		in := workspaces.GetMemberInput{UserID: uid,
			WorkspaceID: wsID}

		_, err := r.HandleGetMember(t.Context(), in)
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to get workspace member")
	})
}
