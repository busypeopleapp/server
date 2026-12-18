package e2ee

import (
	"context"
	"crypto/ed25519"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// SetIdentity sets the actor's signing key. The first one creates their
// identity. A different one is a new identity: every device is revoked,
// and contacts' verifications lapse; private chats tell their members.
// Setting the current key again changes nothing.
func (i *Instance) SetIdentity(
	ctx context.Context,
	user types.IDV7,
	signingKey []byte,
	tx ...pgx.Tx,
) (Identity, error) {
	if len(signingKey) != ed25519.PublicKeySize {
		return Identity{}, ErrInvalidKey
	}
	ownTx, txs, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return Identity{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := i.db.Write().GetRepository().WithTx(txs[0])

	_, err = q.InsertE2EEIdentity(ctx, &repository.InsertE2EEIdentityParams{UserID: user, SigningKey: signingKey})
	switch {
	case db.IsErrNotFound(err):
		if _, err = i.replaceIdentity(ctx, q, txs[0], user, signingKey); err != nil {
			return Identity{}, err
		}
	case err != nil:
		i.logger.Warn("failed to create identity", zap.Error(err))
		return Identity{}, db.Error(err)
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Identity{}, err
	}
	return i.Identity(ctx, user, user)
}

// Identity returns a user's identity with their active devices: the
// actor's own, or that of someone they share a workspace with.
func (i *Instance) Identity(ctx context.Context, actor, user types.IDV7, tx ...pgx.Tx) (Identity, error) {
	q := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	if err := i.requireShared(ctx, q, actor, user); err != nil {
		return Identity{}, err
	}
	row, err := q.SelectE2EEIdentity(ctx, user)
	if db.IsErrNotFound(err) {
		return Identity{}, ErrNoIdentity
	}
	if err != nil {
		i.logger.Warn("failed to read identity", zap.Error(err))
		return Identity{}, db.Error(err)
	}
	devices, err := q.SelectUserE2EEDevices(ctx, user)
	if err != nil {
		i.logger.Warn("failed to list devices", zap.Error(err))
		return Identity{}, db.Error(err)
	}
	out := Identity{User: user, SigningKey: row.SigningKey, Version: row.Version, ChangedAt: row.ChangedAt}
	for _, d := range devices {
		out.Devices = append(out.Devices, deviceFromDB(d))
	}
	return out, nil
}

// Identities returns the identities of users, each with its active
// devices, by user. Users without an identity, and users the actor shares
// no workspace with, are left out.
func (i *Instance) Identities(
	ctx context.Context,
	actor types.IDV7,
	users []types.IDV7,
	tx ...pgx.Tx,
) ([]Identity, error) {
	if len(users) == 0 {
		return []Identity{}, nil
	}
	q := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	rows, err := q.SelectSharedE2EEIdentities(ctx, &repository.SelectSharedE2EEIdentitiesParams{
		Users: users, Actor: actor,
	})
	if err != nil {
		i.logger.Warn("failed to read identities", zap.Error(err))
		return nil, db.Error(err)
	}
	if len(rows) == 0 {
		return []Identity{}, nil
	}
	found := make([]types.IDV7, 0, len(rows))
	for _, r := range rows {
		found = append(found, r.User)
	}
	devices, err := q.SelectUsersE2EEDevices(ctx, found)
	if err != nil {
		i.logger.Warn("failed to list devices", zap.Error(err))
		return nil, db.Error(err)
	}
	byUser := make(map[types.IDV7][]Device, len(rows))
	for _, d := range devices {
		byUser[d.User] = append(byUser[d.User], deviceFromDB(d))
	}
	out := make([]Identity, 0, len(rows))
	for _, r := range rows {
		out = append(out, Identity{
			User: r.User, SigningKey: r.SigningKey, Version: r.Version, ChangedAt: r.ChangedAt, Devices: byUser[r.User],
		})
	}
	return out, nil
}

// replaceIdentity replaces an existing signing key by a different one;
// the same one is kept as is.
func (i *Instance) replaceIdentity(
	ctx context.Context,
	q *repository.Queries,
	tx pgx.Tx,
	user types.IDV7,
	signingKey []byte,
) (*repository.E2eeIdentity, error) {
	current, err := q.SelectE2EEIdentity(ctx, user)
	if err != nil {
		i.logger.Warn("failed to read identity", zap.Error(err))
		return nil, db.Error(err)
	}
	if ed25519.PublicKey(current.SigningKey).Equal(ed25519.PublicKey(signingKey)) {
		return current, nil
	}
	row, err := q.ReplaceE2EEIdentity(ctx, &repository.ReplaceE2EEIdentityParams{SigningKey: signingKey, UserID: user})
	if err != nil {
		i.logger.Warn("failed to replace identity", zap.Error(err))
		return nil, db.Error(err)
	}
	if err = q.RevokeUserE2EEDevices(ctx, user); err != nil {
		i.logger.Warn("failed to revoke devices", zap.Error(err))
		return nil, db.Error(err)
	}
	if err = i.publish(ctx, tx, user, row.Version, messages.E2EEIdentityNew, nil); err != nil {
		return nil, err
	}
	return row, nil
}

// currentIdentity returns the actor's identity row, [ErrNoIdentity]
// without one.
func (i *Instance) currentIdentity(
	ctx context.Context,
	q repository.TXQuerier,
	user types.IDV7,
) (*repository.E2eeIdentity, error) {
	row, err := q.SelectE2EEIdentity(ctx, user)
	if db.IsErrNotFound(err) {
		return nil, ErrNoIdentity
	}
	if err != nil {
		i.logger.Warn("failed to read identity", zap.Error(err))
		return nil, db.Error(err)
	}
	return row, nil
}
