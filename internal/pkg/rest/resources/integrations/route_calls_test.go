package integrations_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	module "busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest/resources/integrations"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

func Test_Resources_HandleGetCalls(t *testing.T) {
	ws, admin, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	callsIn := func(t *testing.T) integrations.CallsInput {
		t.Helper()
		in := integrations.CallsInput{AuthenticatedWorkspaceAdmin: adminIn(ws, admin), ID: id}
		require.Nil(t, in.UnmarshalHeaders(t.Context()))
		return in
	}

	t.Run("the calls, newest first", func(t *testing.T) {
		r, m := getInstance(t)
		now := time.Now()
		calls := []module.Call{
			{
				ID: types.NewIDV7Random(), Method: http.MethodGet, Route: "/projects/{id}", Scope: "tasks:read",
				Status: http.StatusOK, Outcome: module.OutcomeOK, Target: &module.Target{Type: "projects", ID: "p1"},
				Duration: 12 * time.Millisecond, CreatedAt: now,
			},
			{
				ID: types.NewIDV7Random(), Method: http.MethodPost, Route: "/chats/{id}/messages",
				Status: http.StatusForbidden, Outcome: module.OutcomeDenied, CreatedAt: now.Add(-time.Second),
			},
		}
		m.On("Calls", mock.Anything, ws, id, route.DefaultPageSize, int32(0)).
			Return(calls, int64(2), nil).Once()

		resp, err := r.HandleGetCalls(t.Context(), callsIn(t))
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		out, ok := resp.Response.(integrations.CallsListOutput)
		require.True(t, ok)
		require.Len(t, out.List, 2)
		assert.Equal(t, calls[0].ID, out.List[0].ID)
		assert.Equal(t, new("tasks:read"), out.List[0].Scope)
		assert.Equal(t, &integrations.CallTargetOutput{Type: "projects", ID: "p1"}, out.List[0].Target)
		assert.Equal(t, int64(12), out.List[0].DurationMS)
		assert.Equal(t, "ok", out.List[0].Outcome)
		assert.Nil(t, out.List[1].Scope)
		assert.Nil(t, out.List[1].Target)
		assert.Equal(t, "denied", out.List[1].Outcome)
	})

	t.Run("not found", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("Calls", mock.Anything, ws, id, route.DefaultPageSize, int32(0)).
			Return(nil, int64(0), module.ErrNoSuchIntegration).Once()
		_, err := r.HandleGetCalls(t.Context(), callsIn(t))
		assertRESTError(t, err, resterrors.NotFound)
	})
}
