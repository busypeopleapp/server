package e2ee

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ErrInvalidKeyPackages is returned for no key package, too many, or one
// too large.
var ErrInvalidKeyPackages = errors.New("invalid key packages")

// Key package bounds.
const (
	// MaxKeyPackagesUpload is the number of key packages one upload adds.
	MaxKeyPackagesUpload = 100
	// MaxKeyPackages is the number of one-time key packages a device keeps.
	MaxKeyPackages = 200
	// MaxKeyPackageSize bounds a key package, in bytes.
	MaxKeyPackageSize = 16 * 1024
	// MaxClaimUsers bounds the users of one claim.
	MaxClaimUsers = 100
)

// ClaimedKeyPackage is a key package of a device, taken to add it to a
// group.
type ClaimedKeyPackage struct {
	User       types.IDV7
	Device     types.IDV7
	KeyPackage []byte
	// LastResort tells it is the device's last-resort key package, reused:
	// the device has no one-time one left.
	LastResort bool
}

// AddKeyPackages adds one-time key packages to a device of the actor, and
// replaces its last-resort one when given. Returns how many one-time key
// packages it has.
func (i *Instance) AddKeyPackages(
	ctx context.Context,
	user, device types.IDV7,
	packages [][]byte,
	lastResort []byte,
	tx ...pgx.Tx,
) (int64, error) {
	if len(packages) > MaxKeyPackagesUpload || (len(packages) == 0 && lastResort == nil) ||
		len(lastResort) > MaxKeyPackageSize {
		return 0, ErrInvalidKeyPackages
	}
	for _, p := range packages {
		if len(p) == 0 || len(p) > MaxKeyPackageSize {
			return 0, ErrInvalidKeyPackages
		}
	}
	ownTx, txs, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return 0, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := i.db.Write().GetRepository().WithTx(txs[0])

	if err = i.requireOwnDevice(ctx, q, user, device); err != nil {
		return 0, err
	}
	count, err := q.CountE2EEKeyPackages(ctx, device)
	if err != nil {
		i.logger.Warn("failed to count key packages", zap.Error(err))
		return 0, db.Error(err)
	}
	if count+int64(len(packages)) > MaxKeyPackages {
		return 0, ErrInvalidKeyPackages
	}
	if len(packages) > 0 {
		if err = q.InsertE2EEKeyPackages(ctx, &repository.InsertE2EEKeyPackagesParams{
			Device: device, KeyPackages: packages,
		}); err != nil {
			i.logger.Warn("failed to add key packages", zap.Error(err))
			return 0, db.Error(err)
		}
	}
	if lastResort != nil {
		if err = q.ReplaceE2EELastResortKeyPackage(ctx, &repository.ReplaceE2EELastResortKeyPackageParams{
			Device: device, KeyPackage: lastResort,
		}); err != nil {
			i.logger.Warn("failed to set last-resort key package", zap.Error(err))
			return 0, db.Error(err)
		}
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return 0, err
	}
	KeysKeyPackagesUploadedTotal.Add(float64(len(packages)))
	return count + int64(len(packages)), nil
}

// KeyPackagesCount returns how many one-time key packages a device of the
// actor has left, for it to top them up.
func (i *Instance) KeyPackagesCount(ctx context.Context, user, device types.IDV7) (int64, error) {
	q := i.db.Read().GetRepository()
	if err := i.requireOwnDevice(ctx, q, user, device); err != nil {
		return 0, err
	}
	count, err := q.CountE2EEKeyPackages(ctx, device)
	if err != nil {
		i.logger.Warn("failed to count key packages", zap.Error(err))
		return 0, db.Error(err)
	}
	return count, nil
}

// ClaimKeyPackages takes a key package of every active device of `users`,
// to add them to a group: users the actor shares a workspace with only.
// Devices without any key package are left out; the adding client tells.
func (i *Instance) ClaimKeyPackages(
	ctx context.Context,
	actor types.IDV7,
	users []types.IDV7,
	tx ...pgx.Tx,
) ([]ClaimedKeyPackage, error) {
	if len(users) == 0 || len(users) > MaxClaimUsers {
		return nil, ErrInvalidKeyPackages
	}
	ownTx, txs, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return nil, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := i.db.Write().GetRepository().WithTx(txs[0])

	var out []ClaimedKeyPackage
	for _, user := range users {
		if err = i.requireShared(ctx, q, actor, user); err != nil {
			return nil, err
		}
		devices, listErr := q.SelectUserE2EEDevices(ctx, user)
		if listErr != nil {
			i.logger.Warn("failed to list devices", zap.Error(listErr))
			return nil, db.Error(listErr)
		}
		for _, d := range devices {
			kp, claimErr := q.ClaimE2EEKeyPackage(ctx, d.ID)
			if db.IsErrNotFound(claimErr) {
				continue
			}
			if claimErr != nil {
				i.logger.Warn("failed to claim key package", zap.Error(claimErr))
				return nil, db.Error(claimErr)
			}
			out = append(out, ClaimedKeyPackage{
				User: user, Device: d.ID, KeyPackage: kp.KeyPackage, LastResort: kp.LastResort,
			})
		}
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return nil, err
	}
	KeysKeyPackagesClaimedTotal.Add(float64(len(out)))
	return out, nil
}
