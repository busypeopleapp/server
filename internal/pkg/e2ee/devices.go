package e2ee

import (
	"context"
	"crypto/ed25519"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrNoSuchDevice is returned for a device that is not the actor's, or
	// was revoked.
	ErrNoSuchDevice = errors.New("no such device")
	// ErrInvalidSignature is returned for a device whose credential is not
	// signed by the user's signing key.
	ErrInvalidSignature = errors.New("device not signed by the identity")
	// ErrInvalidDevice is returned for a missing or too long device name,
	// or a credential too large.
	ErrInvalidDevice = errors.New("invalid device")
	// ErrTooManyDevices is returned when the user has [MaxDevices] active
	// devices.
	ErrTooManyDevices = errors.New("too many devices")
)

// Device bounds.
const (
	MaxDevices          = 20
	MaxDeviceNameLength = 100
	MaxCredentialSize   = 4096
)

// Device is a device of a user: its own MLS identity (`Credential`), signed
// by the user's signing key.
type Device struct {
	ID              types.IDV7
	User            types.IDV7
	Name            string
	Credential      []byte
	Signature       []byte
	IdentityVersion int32
	CreatedAt       time.Time
}

// AddDeviceParams describes a new device.
type AddDeviceParams struct {
	Name       string
	Credential []byte
	// Signature is the Ed25519 signature of the credential by the user's
	// signing key: clients refuse unsigned devices, so the server cannot
	// slip one in; it checks it too, refusing garbage early.
	Signature []byte
}

// AddDevice registers a device of the actor, signed by their signing key.
func (i *Instance) AddDevice(ctx context.Context, user types.IDV7, p AddDeviceParams, tx ...pgx.Tx) (Device, error) {
	name := strings.TrimSpace(p.Name)
	if name == "" || utf8.RuneCountInString(name) > MaxDeviceNameLength ||
		len(p.Credential) == 0 || len(p.Credential) > MaxCredentialSize {
		return Device{}, ErrInvalidDevice
	}
	ownTx, txs, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return Device{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := i.db.Write().GetRepository().WithTx(txs[0])

	identity, err := i.currentIdentity(ctx, q, user)
	if err != nil {
		return Device{}, err
	}
	if len(p.Signature) != ed25519.SignatureSize ||
		!ed25519.Verify(identity.SigningKey, p.Credential, p.Signature) {
		return Device{}, ErrInvalidSignature
	}
	count, err := q.CountUserE2EEDevices(ctx, user)
	if err != nil {
		i.logger.Warn("failed to count devices", zap.Error(err))
		return Device{}, db.Error(err)
	}
	if count >= MaxDevices {
		return Device{}, ErrTooManyDevices
	}
	row, err := q.InsertE2EEDevice(ctx, &repository.InsertE2EEDeviceParams{
		UserID: user, Name: name, Credential: p.Credential, Signature: p.Signature, IdentityVersion: identity.Version,
	})
	if err != nil {
		i.logger.Warn("failed to add device", zap.Error(err))
		return Device{}, db.Error(err)
	}
	if err = i.publish(ctx, txs[0], user, identity.Version, messages.E2EEDeviceAdded, &row.ID); err != nil {
		return Device{}, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Device{}, err
	}
	return deviceFromDB(row), nil
}

// RevokeDevice revokes a device of the actor: it gets no key, and its key
// packages go. Private chats then remove it from their groups.
func (i *Instance) RevokeDevice(ctx context.Context, user, id types.IDV7, tx ...pgx.Tx) error {
	ownTx, txs, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := i.db.Write().GetRepository().WithTx(txs[0])

	revoked, err := q.RevokeE2EEDevice(ctx, &repository.RevokeE2EEDeviceParams{ID: id, UserID: user})
	if err == nil && revoked == 0 {
		return ErrNoSuchDevice
	}
	if err != nil {
		i.logger.Warn("failed to revoke device", zap.Error(err))
		return db.Error(err)
	}
	identity, err := i.currentIdentity(ctx, q, user)
	if err != nil {
		return err
	}
	if err = i.publish(ctx, txs[0], user, identity.Version, messages.E2EEDeviceRevoked, &id); err != nil {
		return err
	}
	return db.CommitIfOwned(ctx, &ownTx)
}

// requireOwnDevice refuses a device that is not an active one of the
// user.
func (i *Instance) requireOwnDevice(ctx context.Context, q repository.TXQuerier, user, id types.IDV7) error {
	row, err := q.SelectE2EEDevice(ctx, id)
	if db.IsErrNotFound(err) {
		return ErrNoSuchDevice
	}
	if err != nil {
		i.logger.Warn("failed to read device", zap.Error(err))
		return db.Error(err)
	}
	if row.User != user || row.RevokedAt.Valid {
		return ErrNoSuchDevice
	}
	return nil
}

func deviceFromDB(r *repository.E2eeDevice) Device {
	return Device{
		ID:              r.ID,
		User:            r.User,
		Name:            r.Name,
		Credential:      r.Credential,
		Signature:       r.Signature,
		IdentityVersion: r.IdentityVersion,
		CreatedAt:       r.CreatedAt,
	}
}
