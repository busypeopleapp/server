package broker_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/messaging/azservicebus"
	"github.com/Azure/azure-sdk-for-go/sdk/messaging/azservicebus/admin"
	"github.com/Azure/go-amqp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/pkg/types"
	brokerMocks "busypeople.tech/server/testhelpers/mocks/internals/broker"
)

const sbInstance = "pod-1-abcd1234"

type sbMocks struct {
	admin  *brokerMocks.ServiceBusAdmin
	client *brokerMocks.ServiceBusClient
	cancel context.CancelCauseFunc
}

func Test_ServiceBus_Names(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "busypeople/chat", broker.ServiceBusTopicName(broker.ChannelChat))
	assert.Equal(t, "busypeople/settings", broker.ServiceBusTopicName(broker.ChannelSettings))

	ws := types.NewIDV7Random().String()
	assert.Equal(t, "k-"+ws, broker.ServiceBusRuleName(ws))
	hashed := broker.ServiceBusRuleName("a key/with spaces")
	assert.True(t, strings.HasPrefix(hashed, "h-"))
	assert.Len(t, hashed, 42)
	assert.Equal(t, hashed, broker.ServiceBusRuleName("a key/with spaces"))
	assert.LessOrEqual(t, len(broker.ServiceBusRuleName(strings.Repeat("x", 49))), 50)

	assert.Equal(t, "my-pod", broker.ServiceBusInstanceName("my-pod"))
	valid := regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,49}$`)
	first, second := broker.ServiceBusInstanceName(""), broker.ServiceBusInstanceName("")
	assert.Regexp(t, valid, first)
	assert.LessOrEqual(t, len(first), 50)
	assert.NotEqual(t, first, second, "each process gets its own subscriptions")
}

func Test_ServiceBus_Send(t *testing.T) {
	t.Parallel()

	t.Run("routed message carries its key as subject", func(t *testing.T) {
		t.Parallel()
		sb, m := getServiceBus(t)
		sender := expectSender(t, m, broker.ChannelChat)
		sender.On("SendMessage", mock.Anything, mock.MatchedBy(func(msg *azservicebus.Message) bool {
			var env messages.Envelope
			return msg.Subject != nil && *msg.Subject == "ws-1" &&
				*msg.ContentType == "application/json" &&
				json.Unmarshal(msg.Body, &env) == nil && env.RoutingKey == "ws-1"
		}), (*azservicebus.SendMessageOptions)(nil)).Return(nil).Once()

		s, err := sb.MakeSender(t.Context(), broker.ChannelChat)
		require.NoError(t, err)
		require.NoError(t, s.Send(t.Context(), envelope(broker.ChannelChat, "ws-1", 10)))
		assert.True(t, sb.Connected())
	})

	t.Run("topic message has no subject", func(t *testing.T) {
		t.Parallel()
		sb, m := getServiceBus(t)
		sender := expectSender(t, m, broker.ChannelNormal)
		sender.On("SendMessage", mock.Anything, mock.MatchedBy(func(msg *azservicebus.Message) bool {
			return msg.Subject == nil
		}), (*azservicebus.SendMessageOptions)(nil)).Return(nil).Once()

		s, err := sb.MakeSender(t.Context(), broker.ChannelNormal)
		require.NoError(t, err)
		require.NoError(t, s.Send(t.Context(), envelope(broker.ChannelNormal, "", 10)))
	})

	t.Run("routed message without key is permanent", func(t *testing.T) {
		t.Parallel()
		sb, m := getServiceBus(t)
		expectSender(t, m, broker.ChannelChat)
		s, err := sb.MakeSender(t.Context(), broker.ChannelChat)
		require.NoError(t, err)
		assert.ErrorIs(t, s.Send(t.Context(), envelope(broker.ChannelChat, "", 10)), broker.ErrPermanent)
	})

	t.Run("too large message is permanent", func(t *testing.T) {
		t.Parallel()
		sb, m := getServiceBus(t)
		expectSender(t, m, broker.ChannelNormal)
		s, err := sb.MakeSender(t.Context(), broker.ChannelNormal)
		require.NoError(t, err)
		err = s.Send(t.Context(), envelope(broker.ChannelNormal, "", broker.ServiceBusMaxBodySize))
		assert.ErrorIs(t, err, broker.ErrPermanent)
	})

	t.Run("failed send is retried and marks the broker down", func(t *testing.T) {
		t.Parallel()
		sb, m := getServiceBus(t)
		sender := expectSender(t, m, broker.ChannelNormal)
		sender.On("SendMessage", mock.Anything, mock.Anything, mock.Anything).
			Return(errors.New("connection lost")).Once()
		s, err := sb.MakeSender(t.Context(), broker.ChannelNormal)
		require.NoError(t, err)
		require.True(t, sb.Connected())
		require.ErrorIs(t, s.Send(t.Context(), envelope(broker.ChannelNormal, "", 10)), broker.ErrPublish)
		assert.False(t, sb.Connected())
	})

	for name, tt := range map[string]struct {
		err         error
		connected   bool
		unavailable bool
	}{
		"connection lost":     {err: errors.New("connection lost"), unavailable: true},
		"message too large":   {err: azservicebus.ErrMessageTooLarge, connected: true},
		"message not allowed": {err: &amqp.Error{Condition: amqp.ErrCondNotAllowed}, connected: true},
		"topic full": {
			err: &amqp.Error{Condition: amqp.ErrCondResourceLimitExceeded}, connected: true, unavailable: true,
		},
		"throttled": {err: &amqp.Error{Condition: "com.microsoft:server-busy"}, unavailable: true},
	} {
		t.Run("failed send: "+name, func(t *testing.T) {
			t.Parallel()
			sb, m := getServiceBus(t)
			sender := expectSender(t, m, broker.ChannelNormal)
			sender.On("SendMessage", mock.Anything, mock.Anything, mock.Anything).Return(tt.err).Once()
			s, err := sb.MakeSender(t.Context(), broker.ChannelNormal)
			require.NoError(t, err)
			err = s.Send(t.Context(), envelope(broker.ChannelNormal, "", 10))
			require.ErrorIs(t, err, broker.ErrPublish)
			assert.Equal(t, tt.unavailable, errors.Is(err, broker.ErrUnavailable))
			assert.Equal(t, tt.connected, sb.Connected())
		})
	}

	// Nothing is sent while disconnected: the probe must be enough to
	// connect again.
	t.Run("the probe reconnects", func(t *testing.T) {
		t.Parallel()
		sb, m := getServiceBus(t)
		var reconnected int
		sb.OnReconnect(func() { reconnected++ })
		m.admin.On("GetNamespaceProperties", mock.Anything, mock.Anything).
			Return(admin.GetNamespacePropertiesResponse{}, assert.AnError).Once()
		require.Error(t, sb.Probe(t.Context()))
		assert.False(t, sb.Connected())
		m.admin.On("GetNamespaceProperties", mock.Anything, mock.Anything).
			Return(admin.GetNamespacePropertiesResponse{}, nil).Twice()
		require.NoError(t, sb.Probe(t.Context()))
		require.NoError(t, sb.Probe(t.Context()))
		assert.True(t, sb.Connected())
		assert.Equal(t, 1, reconnected)
	})

	t.Run("topic creation failure", func(t *testing.T) {
		t.Parallel()
		sb, m := getServiceBus(t)
		m.admin.On("CreateTopic", mock.Anything, "busypeople/normal", (*admin.CreateTopicOptions)(nil)).
			Return(admin.CreateTopicResponse{}, &azcore.ResponseError{StatusCode: http.StatusForbidden}).Once()
		_, err := sb.MakeSender(t.Context(), broker.ChannelNormal)
		assert.ErrorIs(t, err, broker.ErrDriver)
	})
}

func Test_ServiceBus_Subscriptions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		channel      broker.Channel
		subscription string
		autoDelete   bool
		falseDefault bool
	}{
		{broker.ChannelNormal, broker.ServiceBusSharedSubscription, false, false},
		{broker.ChannelSettings, sbInstance, true, false},
		{broker.ChannelChat, sbInstance, true, true},
	}
	for _, c := range cases {
		t.Run(c.channel.String(), func(t *testing.T) {
			t.Parallel()
			sb, m := getServiceBus(t)
			topic := broker.ServiceBusTopicName(c.channel)
			expectTopic(m, topic)
			m.admin.On("CreateSubscription", mock.Anything, topic, c.subscription,
				mock.MatchedBy(func(o *admin.CreateSubscriptionOptions) bool {
					p := o.Properties
					if *p.LockDuration != "PT60S" || *p.MaxDeliveryCount != 10 {
						return false
					}
					if c.autoDelete != (p.AutoDeleteOnIdle != nil && *p.AutoDeleteOnIdle == "PT5M") {
						return false
					}
					if !c.falseDefault {
						return p.DefaultRule == nil
					}
					f, ok := p.DefaultRule.Filter.(*admin.CorrelationFilter)
					return p.DefaultRule.Name == "$Default" && ok && *f.Subject == broker.ServiceBusNoKey
				})).
				Return(admin.CreateSubscriptionResponse{}, &azcore.ResponseError{StatusCode: http.StatusConflict}).
				Once()
			expectIdleReceiver(t, m, topic, c.subscription)

			_, err := sb.MakeReceiver(t.Context(), c.channel)
			require.NoError(t, err)
		})
	}
}

func Test_ServiceBus_Bind(t *testing.T) {
	t.Parallel()

	t.Run("bindings are counted", func(t *testing.T) {
		t.Parallel()
		sb, m := getServiceBus(t)
		topic := makeRoutedReceiver(t, sb, m)
		ws := types.NewIDV7Random().String()
		m.admin.On("CreateRule", mock.Anything, topic, sbInstance, mock.MatchedBy(func(o *admin.CreateRuleOptions) bool {
			f, ok := o.Filter.(*admin.CorrelationFilter)
			return ok && *o.Name == "k-"+ws && *f.Subject == ws
		})).
			Return(admin.CreateRuleResponse{}, nil).
			Once()

		require.NoError(t, sb.Bind(t.Context(), broker.ChannelChat, ws))
		require.NoError(t, sb.Bind(t.Context(), broker.ChannelChat, ws))
		require.NoError(t, sb.Unbind(t.Context(), broker.ChannelChat, ws))

		m.admin.On("DeleteRule", mock.Anything, topic, sbInstance, "k-"+ws, (*admin.DeleteRuleOptions)(nil)).
			Return(admin.DeleteRuleResponse{}, &azcore.ResponseError{StatusCode: http.StatusNotFound}).Once()
		require.NoError(t, sb.Unbind(t.Context(), broker.ChannelChat, ws))
		require.NoError(t, sb.Unbind(t.Context(), broker.ChannelChat, ws), "unbinding a key not bound is a no-op")
	})

	t.Run("an existing rule is fine", func(t *testing.T) {
		t.Parallel()
		sb, m := getServiceBus(t)
		makeRoutedReceiver(t, sb, m)
		m.admin.On("CreateRule", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(admin.CreateRuleResponse{}, &azcore.ResponseError{StatusCode: http.StatusConflict}).Once()
		require.NoError(t, sb.Bind(t.Context(), broker.ChannelChat, "ws"))
	})

	t.Run("failure", func(t *testing.T) {
		t.Parallel()
		sb, m := getServiceBus(t)
		makeRoutedReceiver(t, sb, m)
		m.admin.On("CreateRule", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(admin.CreateRuleResponse{}, errors.New("unreachable")).Once()
		require.ErrorIs(t, sb.Bind(t.Context(), broker.ChannelChat, "ws"), broker.ErrDriver)
		assert.False(t, sb.Connected())
	})

	t.Run("no receiver", func(t *testing.T) {
		t.Parallel()
		sb, _ := getServiceBus(t)
		assert.ErrorIs(t, sb.Bind(t.Context(), broker.ChannelChat, "ws"), broker.ErrDriver)
	})
}

func Test_ServiceBus_Receive(t *testing.T) {
	t.Parallel()

	t.Run("ack completes, nack abandons", func(t *testing.T) {
		t.Parallel()
		sb, m := getServiceBus(t)
		topic := broker.ServiceBusTopicName(broker.ChannelNormal)
		expectTopic(m, topic)
		m.admin.On("CreateSubscription", mock.Anything, topic, broker.ServiceBusSharedSubscription, mock.Anything).
			Return(admin.CreateSubscriptionResponse{}, nil).Once()
		first := received(t, envelope(broker.ChannelNormal, "", 10))
		second := received(t, envelope(broker.ChannelNormal, "", 10))
		receiver := expectIdleReceiver(t, m, topic, broker.ServiceBusSharedSubscription, first, second)
		receiver.On("CompleteMessage", mock.Anything, first, (*azservicebus.CompleteMessageOptions)(nil)).
			Return(nil).Once()
		receiver.On("AbandonMessage", mock.Anything, second, (*azservicebus.AbandonMessageOptions)(nil)).
			Return(nil).Once()

		ch, err := sb.MakeReceiver(t.Context(), broker.ChannelNormal)
		require.NoError(t, err)
		in := next(t, ch)
		assert.Equal(t, broker.ChannelNormal.String(), in.Envelope().Channel)
		in.Ack()
		in.Ack() // settled once
		next(t, ch).Nack()
	})

	t.Run("an unparseable message is dead-lettered", func(t *testing.T) {
		t.Parallel()
		sb, m := getServiceBus(t)
		topic := broker.ServiceBusTopicName(broker.ChannelNormal)
		expectTopic(m, topic)
		m.admin.On("CreateSubscription", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(admin.CreateSubscriptionResponse{}, nil).Once()
		bad := &azservicebus.ReceivedMessage{Body: []byte("not an envelope")}
		dead := make(chan struct{})
		receiver := expectIdleReceiver(t, m, topic, broker.ServiceBusSharedSubscription, bad)
		receiver.On("DeadLetterMessage", mock.Anything, bad, mock.MatchedBy(func(o *azservicebus.DeadLetterOptions) bool {
			return *o.Reason == "unparseable envelope"
		})).
			Run(func(mock.Arguments) { close(dead) }).
			Return(nil).
			Once()

		ch, err := sb.MakeReceiver(t.Context(), broker.ChannelNormal)
		require.NoError(t, err)
		select {
		case <-dead:
		case <-time.After(5 * time.Second):
			t.Fatal("not dead-lettered")
		}
		assert.Empty(t, ch)
	})

	t.Run("a failed receive marks the broker down until one works", func(t *testing.T) {
		t.Parallel()
		sb, m := getServiceBus(t)
		topic := broker.ServiceBusTopicName(broker.ChannelNormal)
		expectTopic(m, topic)
		m.admin.On("CreateSubscription", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(admin.CreateSubscriptionResponse{}, nil).Once()
		receiver := brokerMocks.NewServiceBusReceiver(t)
		m.client.On("NewReceiverForSubscription", topic, broker.ServiceBusSharedSubscription).
			Return(receiver, nil).
			Once()
		failed := make(chan struct{})
		receiver.On("ReceiveMessages", mock.Anything, 10, (*azservicebus.ReceiveMessagesOptions)(nil)).
			Run(func(mock.Arguments) { close(failed) }).
			Return(nil, errors.New("connection lost")).Once()
		receiver.On("ReceiveMessages", mock.Anything, 10, (*azservicebus.ReceiveMessagesOptions)(nil)).
			Return(nil, nil).Once()
		blockUntilStopped(t, m, receiver)

		_, err := sb.MakeReceiver(t.Context(), broker.ChannelNormal)
		require.NoError(t, err)
		<-failed
		require.Eventually(t, sb.Connected, 5*time.Second, 10*time.Millisecond)
	})
}

func Test_ServiceBus_Connected(t *testing.T) {
	t.Parallel()

	sb, m := getServiceBus(t)
	m.admin.On("GetNamespaceProperties", mock.Anything, (*admin.GetNamespacePropertiesOptions)(nil)).
		Return(admin.GetNamespacePropertiesResponse{}, errors.New("unreachable")).Once()
	require.Error(t, sb.Probe(t.Context()))
	assert.False(t, sb.Connected())

	m.admin.On("GetNamespaceProperties", mock.Anything, (*admin.GetNamespacePropertiesOptions)(nil)).
		Return(admin.GetNamespacePropertiesResponse{}, nil).Once()
	require.NoError(t, sb.Probe(t.Context()))
	assert.True(t, sb.Connected())

	m.admin.On("GetNamespaceProperties", mock.Anything, (*admin.GetNamespacePropertiesOptions)(nil)).
		Return(admin.GetNamespacePropertiesResponse{}, context.Canceled).Once()
	require.Error(t, sb.Probe(t.Context()))
	assert.True(t, sb.Connected(), "a cancelled call tells nothing")
}

func Test_ServiceBus_Stop(t *testing.T) {
	t.Parallel()

	sb, m := getServiceBus(t)
	topic := makeRoutedReceiver(t, sb, m)
	sender := expectSender(t, m, broker.ChannelChat)
	_, err := sb.MakeSender(t.Context(), broker.ChannelChat)
	require.NoError(t, err)

	m.cancel(errors.New("stopping"))
	sender.On("Close", mock.Anything).Return(nil).Once()
	m.admin.On("DeleteSubscription", mock.Anything, topic, sbInstance, (*admin.DeleteSubscriptionOptions)(nil)).
		Return(admin.DeleteSubscriptionResponse{}, nil).Once()
	m.client.On("Close", mock.Anything).Return(nil).Once()
	sb.Stop(t.Context())
	assert.False(t, sb.Connected())
}

func getServiceBus(t *testing.T) (*broker.ServiceBus, *sbMocks) {
	t.Helper()
	ctx, cancel := context.WithCancelCause(context.Background())
	m := &sbMocks{
		admin:  brokerMocks.NewServiceBusAdmin(t),
		client: brokerMocks.NewServiceBusClient(t),
		cancel: cancel,
	}
	t.Cleanup(func() { cancel(errors.New("test done")) })
	cfg := broker.ServiceBusConfig{Namespace: "test.servicebus.windows.net", MaxDeliveryCount: 10}
	return broker.NewServiceBus(cfg, m.client, m.admin, sbInstance, ctx, zap.NewNop()), m
}

// expectTopic expects a topic to be created, as it already exists.
func expectTopic(m *sbMocks, topic string) {
	m.admin.On("CreateTopic", mock.Anything, topic, (*admin.CreateTopicOptions)(nil)).
		Return(admin.CreateTopicResponse{}, &azcore.ResponseError{StatusCode: http.StatusConflict}).Once()
}

func expectSender(t *testing.T, m *sbMocks, channel broker.Channel) *brokerMocks.ServiceBusSender {
	t.Helper()
	topic := broker.ServiceBusTopicName(channel)
	expectTopic(m, topic)
	sender := brokerMocks.NewServiceBusSender(t)
	m.client.On("NewSender", topic).Return(sender, nil).Once()
	return sender
}

// expectIdleReceiver expects a receiver that hands the given messages,
// then waits until the broker stops.
func expectIdleReceiver(
	t *testing.T,
	m *sbMocks,
	topic, subscription string,
	msgs ...*azservicebus.ReceivedMessage,
) *brokerMocks.ServiceBusReceiver {
	t.Helper()
	receiver := brokerMocks.NewServiceBusReceiver(t)
	m.client.On("NewReceiverForSubscription", topic, subscription).Return(receiver, nil).Once()
	receiver.On("Close", mock.Anything).Return(nil).Maybe()
	if len(msgs) > 0 {
		receiver.On("ReceiveMessages", mock.Anything, 10, (*azservicebus.ReceiveMessagesOptions)(nil)).
			Return(msgs, nil).Once()
	}
	blockUntilStopped(t, m, receiver)
	return receiver
}

// blockUntilStopped makes the receiver wait for messages until the broker
// stops, and the test wait for its receive loop to end.
func blockUntilStopped(t *testing.T, m *sbMocks, receiver *brokerMocks.ServiceBusReceiver) {
	t.Helper()
	stopped := make(chan struct{})
	receiver.On("ReceiveMessages", mock.Anything, 10, (*azservicebus.ReceiveMessagesOptions)(nil)).
		Run(func(args mock.Arguments) {
			<-args.Get(0).(context.Context).Done()
			close(stopped)
		}).
		Return(nil, context.Canceled).Once()
	t.Cleanup(func() {
		m.cancel(errors.New("test done"))
		select {
		case <-stopped:
		case <-time.After(5 * time.Second):
			t.Error("receive loop did not stop")
		}
	})
}

// makeRoutedReceiver creates the chat channel's receiver, as its
// subscription already exists, and gives its topic.
func makeRoutedReceiver(t *testing.T, sb *broker.ServiceBus, m *sbMocks) string {
	t.Helper()
	topic := broker.ServiceBusTopicName(broker.ChannelChat)
	expectTopic(m, topic)
	m.admin.On("CreateSubscription", mock.Anything, topic, sbInstance, mock.Anything).
		Return(admin.CreateSubscriptionResponse{}, nil).Once()
	expectIdleReceiver(t, m, topic, sbInstance)
	_, err := sb.MakeReceiver(t.Context(), broker.ChannelChat)
	require.NoError(t, err)
	return topic
}

// envelope is an envelope of the channel whose data is size bytes long.
func envelope(channel broker.Channel, key string, size int) *messages.Envelope {
	return &messages.Envelope{
		ID:         types.NewIDV7Random(),
		Channel:    channel.String(),
		Type:       messages.TypeUserLogin,
		Data:       []byte(strings.Repeat("x", size)),
		CreatedAt:  time.Now(),
		RoutingKey: key,
	}
}

func received(t *testing.T, env *messages.Envelope) *azservicebus.ReceivedMessage {
	t.Helper()
	body, err := json.Marshal(env)
	require.NoError(t, err)
	return &azservicebus.ReceivedMessage{Body: body}
}

func next(t *testing.T, ch chan broker.Incoming) broker.Incoming {
	t.Helper()
	select {
	case in := <-ch:
		return in
	case <-time.After(5 * time.Second):
		t.Fatal("no message received")
		return nil
	}
}
