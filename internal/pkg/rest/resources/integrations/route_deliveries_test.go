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
	"busypeople.tech/server/pkg/types"
)

func Test_Resources_HandleGetDeliveries(t *testing.T) {
	ws, admin, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	// input is a page of deliveries.
	input := func(t *testing.T, rng string) integrations.DeliveriesInput {
		t.Helper()
		in := integrations.DeliveriesInput{
			AuthenticatedWorkspaceAdmin: adminIn(ws, admin),
			RangeValue:                  rng,
			ID:                          id,
		}
		require.Nil(t, in.UnmarshalHeaders(t.Context()))
		return in
	}

	t.Run("the delivery log", func(t *testing.T) {
		r, m := getInstance(t)
		now := time.Now()
		delivered := module.Delivery{
			Event: types.NewIDV7Random(), Type: module.EventTaskCreated, State: module.DeliveryDelivered,
			Attempts: 1, LastAttemptAt: &now, LastStatus: new(int32(204)), DeliveredAt: &now, CreatedAt: now,
		}
		dropped := module.Delivery{
			Event: types.NewIDV7Random(), Type: module.EventMessageCreated, State: module.DeliveryDropped,
			Attempts: 0, DroppedReason: new("backlog"), CreatedAt: now,
		}
		in := input(t, "items=0-9")
		m.On("Deliveries", mock.Anything, ws, id, in.Limit(), int32(0)).
			Return([]module.Delivery{delivered, dropped}, int64(2), nil).Once()
		resp, err := r.HandleGetDeliveries(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		out, ok := resp.Response.(integrations.DeliveriesListOutput)
		require.True(t, ok)
		require.Len(t, out.List, 2)
		assert.Equal(t, delivered.Event, out.List[0].Event)
		assert.Equal(t, "task.created", out.List[0].Type)
		assert.Equal(t, "delivered", out.List[0].State)
		assert.Equal(t, new(int32(204)), out.List[0].LastStatus)
		assert.Equal(t, "dropped", out.List[1].State)
		assert.Equal(t, new("backlog"), out.List[1].DroppedReason)
	})

	t.Run("not found", func(t *testing.T) {
		r, m := getInstance(t)
		in := input(t, "")
		m.On("Deliveries", mock.Anything, ws, id, in.Limit(), int32(0)).
			Return(nil, int64(0), module.ErrNoSuchIntegration).Once()
		_, err := r.HandleGetDeliveries(t.Context(), in)
		assertRESTError(t, err, resterrors.NotFound)
	})
}

func Test_Resources_HandlePostResumeWebhooks(t *testing.T) {
	ws, admin := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("resumes it", func(t *testing.T) {
		r, m := getInstance(t)
		in := testIntegration(ws)
		in.Manifest.WebhookURL = "https://bot.example/hook"
		m.On("ResumeWebhooks", mock.Anything, ws, in.ID, admin).Return(in, nil).Once()
		m.On("Availability", mock.Anything, ws).Return(nil).Once()
		m.On("Webhooks", mock.Anything, []types.IDV7{in.ID}).
			Return(map[types.IDV7]module.WebhookHealth{in.ID: {State: module.WebhookActive, Pending: 4}}, nil).Once()
		resp, err := r.HandlePostResumeWebhooks(t.Context(), integrations.IDInput{
			AuthenticatedWorkspaceAdmin: adminIn(ws, admin), ID: in.ID,
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		out, ok := resp.Response.(integrations.IntegrationOutput)
		require.True(t, ok)
		assert.Equal(t, integrations.StateActive, out.State)
		require.NotNil(t, out.Webhook)
		assert.Equal(t, "active", out.Webhook.State)
	})

	t.Run("not paused", func(t *testing.T) {
		r, m := getInstance(t)
		id := types.NewIDV7Random()
		m.On("ResumeWebhooks", mock.Anything, ws, id, admin).
			Return(module.Integration{}, module.ErrWebhooksNotPaused).Once()
		_, err := r.HandlePostResumeWebhooks(t.Context(), integrations.IDInput{
			AuthenticatedWorkspaceAdmin: adminIn(ws, admin), ID: id,
		})
		assertRESTError(t, err, resterrors.Conflict)
	})

	t.Run("not found", func(t *testing.T) {
		r, m := getInstance(t)
		id := types.NewIDV7Random()
		m.On("ResumeWebhooks", mock.Anything, ws, id, admin).
			Return(module.Integration{}, module.ErrNoSuchIntegration).Once()
		_, err := r.HandlePostResumeWebhooks(t.Context(), integrations.IDInput{
			AuthenticatedWorkspaceAdmin: adminIn(ws, admin), ID: id,
		})
		assertRESTError(t, err, resterrors.NotFound)
	})
}
