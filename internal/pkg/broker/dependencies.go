package broker

import (
	"context"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/messaging/azservicebus"
	"github.com/Azure/azure-sdk-for-go/sdk/messaging/azservicebus/admin"
)

// HealthSettings gives the broker's health check its durations.
type HealthSettings interface {
	// OutboxMaxAge is the age of the oldest message waiting in the outbox
	// past which the outbox is late.
	OutboxMaxAge(ctx context.Context) time.Duration
}

// ServiceBusAdmin manages the Service Bus entities: the subset of
// *admin.Client the Service Bus driver uses.
type ServiceBusAdmin interface {
	CreateTopic(
		ctx context.Context,
		topicName string,
		options *admin.CreateTopicOptions,
	) (admin.CreateTopicResponse, error)
	CreateSubscription(
		ctx context.Context,
		topicName, subscriptionName string,
		options *admin.CreateSubscriptionOptions,
	) (admin.CreateSubscriptionResponse, error)
	DeleteSubscription(
		ctx context.Context,
		topicName, subscriptionName string,
		options *admin.DeleteSubscriptionOptions,
	) (admin.DeleteSubscriptionResponse, error)
	CreateRule(
		ctx context.Context,
		topicName, subscriptionName string,
		options *admin.CreateRuleOptions,
	) (admin.CreateRuleResponse, error)
	DeleteRule(
		ctx context.Context,
		topicName, subscriptionName, ruleName string,
		options *admin.DeleteRuleOptions,
	) (admin.DeleteRuleResponse, error)
	GetNamespaceProperties(
		ctx context.Context,
		options *admin.GetNamespacePropertiesOptions,
	) (admin.GetNamespacePropertiesResponse, error)
}

// ServiceBusClient opens the senders and receivers of the Service Bus
// driver: *azservicebus.Client, through [NewServiceBusClient].
type ServiceBusClient interface {
	NewSender(topic string) (ServiceBusSender, error)
	NewReceiverForSubscription(topic, subscription string) (ServiceBusReceiver, error)
	Close(ctx context.Context) error
}

// ServiceBusSender sends to a topic: the subset of *azservicebus.Sender
// the Service Bus driver uses.
type ServiceBusSender interface {
	SendMessage(ctx context.Context, message *azservicebus.Message, options *azservicebus.SendMessageOptions) error
	Close(ctx context.Context) error
}

// ServiceBusReceiver receives from a subscription, in peek-lock mode: the
// subset of *azservicebus.Receiver the Service Bus driver uses.
type ServiceBusReceiver interface {
	ReceiveMessages(
		ctx context.Context,
		maxMessages int,
		options *azservicebus.ReceiveMessagesOptions,
	) ([]*azservicebus.ReceivedMessage, error)
	CompleteMessage(
		ctx context.Context,
		message *azservicebus.ReceivedMessage,
		options *azservicebus.CompleteMessageOptions,
	) error
	AbandonMessage(
		ctx context.Context,
		message *azservicebus.ReceivedMessage,
		options *azservicebus.AbandonMessageOptions,
	) error
	DeadLetterMessage(
		ctx context.Context,
		message *azservicebus.ReceivedMessage,
		options *azservicebus.DeadLetterOptions,
	) error
	RenewMessageLock(
		ctx context.Context,
		message *azservicebus.ReceivedMessage,
		options *azservicebus.RenewMessageLockOptions,
	) error
	Close(ctx context.Context) error
}
