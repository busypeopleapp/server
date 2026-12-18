package broker_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/Azure/azure-sdk-for-go/sdk/messaging/azservicebus"
	"github.com/Azure/azure-sdk-for-go/sdk/messaging/azservicebus/admin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/pkg/types"
)

// Test_ServiceBus_Live runs a routed round trip against a real namespace,
// named by BP_TEST_SERVICEBUS_NAMESPACE, with azidentity's default
// credential (az login works). It uses its own subscription, deleted at
// the end, so it may run against a namespace in use.
func Test_ServiceBus_Live(t *testing.T) {
	namespace := os.Getenv("BP_TEST_SERVICEBUS_NAMESPACE")
	if namespace == "" {
		t.Skip("BP_TEST_SERVICEBUS_NAMESPACE is not set: Service Bus is not tested live")
	}
	cred, err := azidentity.NewDefaultAzureCredential(nil)
	require.NoError(t, err)
	client, err := azservicebus.NewClient(namespace, cred, nil)
	require.NoError(t, err)
	adm, err := admin.NewClient(namespace, cred, nil)
	require.NoError(t, err)

	running, cancel := context.WithCancelCause(context.Background())
	defer cancel(errors.New("test done"))
	sb := broker.NewServiceBus(
		broker.ServiceBusConfig{Namespace: namespace, MaxDeliveryCount: 10},
		broker.NewServiceBusSDKClient(
			client,
		),
		adm,
		broker.ServiceBusInstanceName("bp-test-"+types.NewIDV7Random().String()[:8]),
		running,
		zap.NewNop(),
	)
	ctx, done := context.WithTimeout(t.Context(), time.Minute)
	defer done()
	require.NoError(t, sb.Probe(ctx))

	ch, err := sb.MakeReceiver(ctx, broker.ChannelChat)
	require.NoError(t, err)
	defer func() {
		cancel(errors.New("test done"))
		sb.Stop(context.Background())
	}()
	sender, err := sb.MakeSender(ctx, broker.ChannelChat)
	require.NoError(t, err)

	ws := types.NewIDV7Random().String()
	require.NoError(t, sb.Bind(ctx, broker.ChannelChat, ws))
	require.NoError(t, sender.Send(ctx, envelope(broker.ChannelChat, "another workspace", 10)))
	sent := envelope(broker.ChannelChat, ws, 10)
	require.NoError(t, sender.Send(ctx, sent))

	select {
	case in := <-ch:
		assert.Equal(t, sent.ID, in.Envelope().ID, "only the bound key is received")
		in.Ack()
	case <-ctx.Done():
		t.Fatal("no message received")
	}
	require.NoError(t, sb.Unbind(ctx, broker.ChannelChat, ws))
	assert.True(t, sb.Connected())
}
