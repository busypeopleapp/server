package workspaces_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/pkg/types"
)

const (
	planTestFeature plans.Feature  = "ws_plan_test_feature"
	planTestLimit   plans.LimitKey = "ws_plan_test_limit"
)

func init() {
	if err := plans.RegisterFeature(plans.FeatureInfo{Key: planTestFeature, Title: "Feature"}); err != nil {
		panic(err)
	}
	if err := plans.RegisterLimit(plans.LimitInfo{Key: planTestLimit, Title: "Limit"}); err != nil {
		panic(err)
	}
}

// The route is for workspace admins: its input embeds the admin check the
// generated parser runs before the handler.
var _ = workspaces.GetPlanInput{AuthenticatedWorkspaceAdmin: workspace.AuthenticatedWorkspaceAdmin{}}

// expectUsage expects the usage counters of the workspace.
func expectUsage(m *mocks, ws types.IDV7) {
	m.ws.On("MembersCount", mock.Anything, ws).Return(int64(12), nil).Once()
	m.storage.On("StorageUsed", mock.Anything, ws).Return(int64(2048), nil).Once()
	m.chats.On("MessagesCount", mock.Anything, ws).Return(int64(340), nil).Once()
	m.projects.On("CountInWorkspace", mock.Anything, ws).Return(int64(3), nil).Once()
	m.documents.On("CountInWorkspace", mock.Anything, ws).Return(int64(9), nil).Once()
	m.chats.On("CallTimeUsed", mock.Anything, ws, mock.Anything).Return(90*time.Minute, nil).Once()
}

func quota(t *testing.T, out workspaces.WorkspacePlanOutput, key string) workspaces.PlanQuotaOutput {
	t.Helper()
	for _, q := range out.Quotas {
		if q.Key == key {
			return q
		}
	}
	require.Failf(t, "no quota", "%s", key)
	return workspaces.PlanQuotaOutput{}
}

func Test_Resource_HandleGetPlan(t *testing.T) {
	ws := types.NewIDV7Random()
	var in workspaces.GetPlanInput
	in.WorkspaceID = ws

	t.Run("without a plan, everything is included and unlimited", func(t *testing.T) {
		r, m := getInstance(t)
		m.plans.On("Entitlements", mock.Anything, ws).Return(plans.NewEntitlements(nil), nil).Once()
		expectUsage(m, ws)

		resp, err := r.HandleGetPlan(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		out, ok := resp.Response.(workspaces.WorkspacePlanOutput)
		require.True(t, ok)
		assert.Nil(t, out.Plan)
		for _, f := range out.Features {
			assert.True(t, f.Included, f.Key)
		}
		for _, l := range out.Limits {
			assert.Nil(t, l.Value, l.Key)
		}
		members := quota(t, out, "users")
		assert.Nil(t, members.Limit)
		assert.Equal(t, uint64(12), *members.Used)
		assert.Equal(t, uint64(90*60), *quota(t, out, "call_time").Used)
		assert.Nil(t, quota(t, out, "call_participants").Used)
	})

	t.Run("a plan's features, limits and quotas", func(t *testing.T) {
		r, m := getInstance(t)
		plan := plans.NewPlan(&repository.Plan{
			ID: types.NewIDV7Random(), Name: "Team", Description: db.FromString("For teams"),
			Users: db.FromInt4(20), Storage: db.FromInt8(10_000), CallHours: db.FromInt4(5),
			CallParticipants: db.FromInt4(8),
		}, nil, map[plans.LimitKey]int64{planTestLimit: 4})
		m.plans.On("Entitlements", mock.Anything, ws).Return(plans.NewEntitlements(plan), nil).Once()
		expectUsage(m, ws)

		resp, err := r.HandleGetPlan(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(workspaces.WorkspacePlanOutput)
		require.True(t, ok)
		require.NotNil(t, out.Plan)
		assert.Equal(t, "Team", out.Plan.Name)
		assert.Equal(t, "For teams", *out.Plan.Description)
		assert.Contains(t, out.Features, workspaces.PlanFeatureOutput{
			Key: string(planTestFeature), Title: "Feature", Included: false,
		})
		assert.Contains(t, out.Limits, workspaces.PlanSettingLimitOutput{
			Key: string(planTestLimit), Title: "Limit", Value: new(uint64(4)),
		})
		users := quota(t, out, "users")
		assert.Equal(t, "count", users.Unit)
		assert.Equal(t, uint64(20), *users.Limit)
		storage := quota(t, out, "storage")
		assert.Equal(t, "bytes", storage.Unit)
		assert.Equal(t, uint64(10_000), *storage.Limit)
		assert.Equal(t, uint64(2048), *storage.Used)
		assert.Nil(t, quota(t, out, "messages").Limit, "a quota the plan leaves out is unlimited")
		callTime := quota(t, out, "call_time")
		assert.Equal(t, "seconds", callTime.Unit)
		assert.Equal(t, uint64(5*3600), *callTime.Limit)
		assert.Equal(t, uint64(8), *quota(t, out, "call_participants").Limit)
	})

	t.Run("a failing count is an error", func(t *testing.T) {
		r, m := getInstance(t)
		m.plans.On("Entitlements", mock.Anything, ws).Return(plans.NewEntitlements(nil), nil).Once()
		m.ws.On("MembersCount", mock.Anything, ws).Return(int64(0), assert.AnError).Once()

		_, err := r.HandleGetPlan(t.Context(), in)
		require.ErrorIs(t, err, assert.AnError)
	})
}
