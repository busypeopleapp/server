package e2ee

import (
	"context"
	"crypto/ecdh"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrNoSuchLink is returned for a device link that is not the actor's,
	// expired, already answered or already consumed.
	ErrNoSuchLink = errors.New("no such device link")
	// ErrInvalidLink is returned for a link public key that is not an X25519
	// key, or a payload too large.
	ErrInvalidLink = errors.New("invalid device link")
)

// Device link bounds.
const (
	// LinkTTL is how long a device link lives.
	LinkTTL = 10 * time.Minute
	// MaxLinkPayloadSize bounds the encrypted payload, in bytes.
	MaxLinkPayloadSize = 16 * 1024
)

// DeviceLink links a new device to the identity of its user: the new device
// posts an ephemeral X25519 public key (shown as a QR or a short code), an
// existing device posts the signing key encrypted to it, the new device
// takes it once. The server relays ciphertext only.
type DeviceLink struct {
	ID        types.IDV7
	PublicKey []byte
	// Answered tells an existing device posted the payload.
	Answered  bool
	ExpiresAt time.Time
}

// OpenLink starts linking a new device of the actor.
func (i *Instance) OpenLink(ctx context.Context, user types.IDV7, publicKey []byte, tx ...pgx.Tx) (DeviceLink, error) {
	if _, err := ecdh.X25519().NewPublicKey(publicKey); err != nil {
		return DeviceLink{}, ErrInvalidLink
	}
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	if err := q.DeleteExpiredE2EEDeviceLinks(ctx); err != nil {
		i.logger.Warn("failed to drop expired device links", zap.Error(err))
	}
	row, err := q.InsertE2EEDeviceLink(ctx, &repository.InsertE2EEDeviceLinkParams{
		UserID: user, PublicKey: publicKey, ExpiresAt: time.Now().Add(LinkTTL),
	})
	if err != nil {
		i.logger.Warn("failed to open device link", zap.Error(err))
		return DeviceLink{}, db.Error(err)
	}
	return linkFromDB(row), nil
}

// Link returns a device link of the actor, for an existing device to check
// the public key the new one shows.
func (i *Instance) Link(ctx context.Context, user, id types.IDV7) (DeviceLink, error) {
	row, err := i.db.Read().GetRepository().SelectE2EEDeviceLink(ctx, &repository.SelectE2EEDeviceLinkParams{
		ID: id, UserID: user,
	})
	if db.IsErrNotFound(err) {
		return DeviceLink{}, ErrNoSuchLink
	}
	if err != nil {
		i.logger.Warn("failed to read device link", zap.Error(err))
		return DeviceLink{}, db.Error(err)
	}
	return linkFromDB(row), nil
}

// AnswerLink posts, from an existing device, the payload for the new one:
// the signing key, encrypted to the link's public key. Once.
func (i *Instance) AnswerLink(ctx context.Context, user, id types.IDV7, payload []byte, tx ...pgx.Tx) error {
	if len(payload) == 0 || len(payload) > MaxLinkPayloadSize {
		return ErrInvalidLink
	}
	n, err := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...).SetE2EEDeviceLinkPayload(ctx,
		&repository.SetE2EEDeviceLinkPayloadParams{Payload: payload, ID: id, UserID: user})
	if err != nil {
		i.logger.Warn("failed to answer device link", zap.Error(err))
		return db.Error(err)
	}
	if n == 0 {
		return ErrNoSuchLink
	}
	return nil
}

// ConsumeLink takes the payload of an answered link, for the new device;
// the link is gone afterwards.
func (i *Instance) ConsumeLink(ctx context.Context, user, id types.IDV7, tx ...pgx.Tx) ([]byte, error) {
	payload, err := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...).ConsumeE2EEDeviceLink(ctx,
		&repository.ConsumeE2EEDeviceLinkParams{ID: id, UserID: user})
	if db.IsErrNotFound(err) {
		KeysDeviceLinksTotal.Inc("not_found")
		return nil, ErrNoSuchLink
	}
	if err != nil {
		i.logger.Warn("failed to consume device link", zap.Error(err))
		return nil, db.Error(err)
	}
	KeysDeviceLinksTotal.Inc("linked")
	return payload, nil
}

func linkFromDB(r *repository.E2eeDeviceLink) DeviceLink {
	return DeviceLink{ID: r.ID, PublicKey: r.PublicKey, Answered: r.Payload != nil, ExpiresAt: r.ExpiresAt}
}
