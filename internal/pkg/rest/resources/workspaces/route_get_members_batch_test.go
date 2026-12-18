package workspaces_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_HandleGetMembersBatch(t *testing.T) {
	wsID := types.NewIDV7Random()
	u1 := types.NewIDV7Random()
	u2 := types.NewIDV7Random()

	t.Run("happy path forwards the id list and maps the response", func(t *testing.T) {
		r, m := getInstance(t)
		now := time.Now().UTC()
		members := []wsPkg.WorkspaceMember{
			{UserID: u1, Email: "alice@example.com", IsAdmin: true, Since: now, FirstName: "Alice"},
			{UserID: u2, Email: "bob@example.com", IsAdmin: false, Since: now, FirstName: "Bob"},
		}
		m.ws.EXPECT().GetMembers(t.Context(), wsID, []types.IDV7{u1, u2}).
			Return(members, nil).Once()

		in := workspaces.GetMembersBatchInput{UserIDs: []types.IDV7{u1, u2},
			WorkspaceID: wsID}

		resp, err := r.HandleGetMembersBatch(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(workspaces.WorkspaceMembersOutput)
		require.True(t, ok)
		require.Len(t, out.List, 2)
		assert.Equal(t, u1, out.List[0].UserID)
		assert.True(t, out.List[0].IsAdmin)
		assert.Equal(t, "Alice", out.List[0].FirstName)
		assert.Equal(t, u2, out.List[1].UserID)
		assert.False(t, out.List[1].IsAdmin)
	})

	t.Run("partial match — domain returns subset, route passes it through", func(t *testing.T) {
		// The route doesn't synthesize "missing" entries; the response
		// simply has fewer rows than the input. Caller-side diff is
		// the contract.
		r, m := getInstance(t)
		now := time.Now().UTC()
		m.ws.EXPECT().GetMembers(t.Context(), wsID, []types.IDV7{u1, u2}).
			Return([]wsPkg.WorkspaceMember{
				{UserID: u1, Email: "alice@example.com", Since: now},
			}, nil).Once()

		in := workspaces.GetMembersBatchInput{UserIDs: []types.IDV7{u1, u2},
			WorkspaceID: wsID}

		resp, err := r.HandleGetMembersBatch(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(workspaces.WorkspaceMembersOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		assert.Equal(t, u1, out.List[0].UserID)
	})

	t.Run("domain error bubbles wrapped", func(t *testing.T) {
		r, m := getInstance(t)
		m.ws.EXPECT().GetMembers(t.Context(), wsID, []types.IDV7{u1}).
			Return(nil, db.ErrDB).Once()

		in := workspaces.GetMembersBatchInput{UserIDs: []types.IDV7{u1},
			WorkspaceID: wsID}

		_, err := r.HandleGetMembersBatch(t.Context(), in)
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to get workspace members batch")
	})
}
