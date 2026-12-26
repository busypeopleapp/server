package broker

// Config is the broker configuration.
type Config struct {
	Driver          string `env:"DRIVER"           envDefault:"rabbitmq" validate:"oneof=rabbitmq servicebus"`
	OutboxFrequency uint32 `env:"OUTBOX_FREQUENCY" envDefault:"10"       validate:"min=1,max=60"`
	OutboxCount     uint32 `env:"OUTBOX_COUNT"     envDefault:"500"      validate:"min=1,max=5000"`
	OutboxMaxRetry  uint8  `env:"OUTBOX_MAX_RETRY" envDefault:"3"        validate:"min=0,max=10"`
	// OutboxOnly keeps this process away from the broker: its messages wait
	// in the outbox for a server to send them. Not read from the
	// environment: set with [OutboxOnly].
	OutboxOnly bool
}

/* https://www.rabbitmq.com/docs/uri-query-parameters */

// RabbitMQConfig is the RabbitMQ connection configuration.
type RabbitMQConfig struct {
	Servers     []string `env:"SERVERS"      envDefault:"amqp://127.0.0.1:5672" validate:"min=1"`
	IdleTimeout uint32   `env:"IDLE_TIMEOUT" envDefault:"30"                    validate:"min=1,max=60"`
}

// ServiceBusConfig is the Azure Service Bus configuration. It
// authenticates with Entra ID only (azidentity's default credential:
// workload identity on AKS).
type ServiceBusConfig struct {
	// Namespace is the fully qualified namespace,
	// <name>.servicebus.windows.net.
	Namespace string `env:"NAMESPACE,required" validate:"required,fqdn"`
	// InstanceID names this process's own subscriptions (fanout and
	// routed channels); the hostname and a random suffix when empty.
	InstanceID string `env:"INSTANCE_ID" validate:"omitempty,max=50"`
	// MaxDeliveryCount is how many times a message of a shared
	// subscription is delivered before Service Bus dead-letters it.
	MaxDeliveryCount int32 `env:"MAX_DELIVERY_COUNT" envDefault:"10" validate:"min=1,max=2000"`
}
