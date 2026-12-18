package e2ee

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ErrStaleIdentity is returned when verifying a peer at a version that is
// not their current identity: their key changed since the codes compared.
var ErrStaleIdentity = errors.New("identity changed")

// Verification is a peer the actor verified by comparing safety codes.
type Verification struct {
	Peer            types.IDV7
	IdentityVersion int32
	VerifiedAt      time.Time
	// Changed tells the peer's identity changed since: the mark lapsed, and
	// clients warn.
	Changed bool
}

// Verify marks a peer verified at their identity `version`, which must be
// their current one.
func (i *Instance) Verify(ctx context.Context, user, peer types.IDV7, version int32, tx ...pgx.Tx) error {
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	if err := i.requireShared(ctx, q, user, peer); err != nil {
		return err
	}
	identity, err := i.currentIdentity(ctx, q, peer)
	if err != nil {
		return err
	}
	if identity.Version != version {
		return ErrStaleIdentity
	}
	if err = q.UpsertE2EEVerification(ctx, &repository.UpsertE2EEVerificationParams{
		UserID: user, Peer: peer, IdentityVersion: version,
	}); err != nil {
		i.logger.Warn("failed to verify peer", zap.Error(err))
		return db.Error(err)
	}
	return nil
}

// Unverify removes the mark on a peer.
func (i *Instance) Unverify(ctx context.Context, user, peer types.IDV7, tx ...pgx.Tx) error {
	if _, err := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...).DeleteE2EEVerification(ctx,
		&repository.DeleteE2EEVerificationParams{UserID: user, Peer: peer}); err != nil {
		i.logger.Warn("failed to unverify peer", zap.Error(err))
		return db.Error(err)
	}
	return nil
}

// Verifications lists the peers the actor verified, most recent first,
// with whether their identity changed since.
func (i *Instance) Verifications(ctx context.Context, user types.IDV7) ([]Verification, error) {
	rows, err := i.db.Read().GetRepository().SelectE2EEVerifications(ctx, user)
	if err != nil {
		i.logger.Warn("failed to list verifications", zap.Error(err))
		return nil, db.Error(err)
	}
	out := make([]Verification, 0, len(rows))
	for _, r := range rows {
		out = append(out, Verification{
			Peer: r.Peer, IdentityVersion: r.IdentityVersion, VerifiedAt: r.VerifiedAt, Changed: r.Changed,
		})
	}
	return out, nil
}
