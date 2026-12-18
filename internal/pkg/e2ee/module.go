// Package e2ee holds the end-to-end encryption identities of private chats:
// users' signing keys, their devices and MLS key packages, device linking
// and safety code verifications. The server stores public keys and opaque
// MLS data only. See README.md.
package e2ee

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrNoIdentity is returned when the user has no signing key yet.
	ErrNoIdentity = errors.New("no encryption identity")
	// ErrNoSuchUser is returned for a user the actor shares no workspace
	// with, whose identity they may not see.
	ErrNoSuchUser = errors.New("no such user")
	// ErrInvalidKey is returned for a signing key that is not an Ed25519
	// public key.
	ErrInvalidKey = errors.New("invalid signing key")
)

// Module is the fx module of the encryption identities.
var Module = fx.Module("e2ee",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*broker.Instance), new(*chats.Instance)),
	)),
)

// Instance handles the encryption identities.
type Instance struct {
	broker Broker
	policy WorkspacePolicy
	db     db.Handler
	logger *zap.Logger
}

// Identity is a user's signing key, which signs their devices, and the
// devices it signed.
type Identity struct {
	User       types.IDV7
	SigningKey []byte
	// Version increments with every new signing key: a new identity.
	Version   int32
	ChangedAt time.Time
	Devices   []Device
}

// New creates the encryption identities handler. Bridged (fx.From) params
// come first so the annotation maps them positionally.
func New(b Broker, wp WorkspacePolicy, handler db.Handler, logger *zap.Logger) *Instance {
	return &Instance{broker: b, policy: wp, db: handler, logger: log.ComponentLogger(logger, "e2ee")}
}

// publish announces a change of a user's identity or devices, in the
// transaction of the change.
func (i *Instance) publish(
	ctx context.Context,
	tx pgx.Tx,
	user types.IDV7,
	version int32,
	change string,
	device *types.IDV7,
) error {
	if _, err := i.broker.Publish(ctx, broker.ChannelNormal,
		messages.NewE2EEIdentityUpdated(user, version, change, types.NewNullIDV7FromIDV7(device)),
		broker.WithTX(tx),
	); err != nil {
		return fmt.Errorf("failed to announce the identity change: %w", err)
	}
	return nil
}

// requireShared refuses a peer the actor shares no workspace with; looking
// at oneself is always allowed.
func (i *Instance) requireShared(ctx context.Context, q repository.TXQuerier, actor, peer types.IDV7) error {
	if actor == peer {
		return nil
	}
	shared, err := q.SharesE2EEWorkspace(ctx, &repository.SharesE2EEWorkspaceParams{UserID: actor, Peer: peer})
	if err != nil {
		i.logger.Warn("failed to check shared workspaces", zap.Error(err))
		return db.Error(err)
	}
	if !shared {
		return ErrNoSuchUser
	}
	return nil
}
