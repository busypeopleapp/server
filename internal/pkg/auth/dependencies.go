package auth

import (
	"context"
	"net"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/geoip"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// Broker is the subset of the broker used by the auth module.
type Broker interface {
	// Publish publishes a message to a channel.
	Publish(
		ctx context.Context,
		channel broker.Channel,
		message messages.Message,
		options ...broker.PublishOption,
	) (types.IDV7, error)
}

// GeoIP tells where an IP is, for the location of a session.
type GeoIP interface {
	// Lookup tells where an IP is; false when unknown.
	Lookup(ip net.IP) (geoip.Location, bool)
}

// Settings is the subset of the settings handler used by the auth module.
type Settings interface {
	// GetBool retrieves a boolean setting.
	GetBool(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (bool, error)
	// GetDuration retrieves a duration setting.
	GetDuration(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (time.Duration, error)
	// GetString retrieves a string setting.
	GetString(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (string, error)
	// GetUint8 retrieves a uint8 setting.
	GetUint8(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (uint8, error)
	// GetUint16 retrieves a uint16 setting.
	GetUint16(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (uint16, error)
	// Set persists a setting value.
	Set(ctx context.Context, category, key settings.Key, value any) error
}

// Users is the subset of the users handler used by the auth module.
type Users interface {
	// Get retrieves a user by its identifier.
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (users.User, error)
	// GetByEmail retrieves a user by its email address.
	GetByEmail(ctx context.Context, email string, tx ...pgx.Tx) (users.User, error)
}
