package e2ee

import (
	"context"

	"github.com/jackc/pgx/v5"

	module "busypeople.tech/server/internal/pkg/e2ee"
	"busypeople.tech/server/pkg/types"
)

// E2EE is the subset of the encryption identities handler used by the
// resource.
type E2EE interface {
	SetIdentity(ctx context.Context, user types.IDV7, signingKey []byte, tx ...pgx.Tx) (module.Identity, error)
	Identity(ctx context.Context, actor, user types.IDV7, tx ...pgx.Tx) (module.Identity, error)
	Identities(ctx context.Context, actor types.IDV7, users []types.IDV7, tx ...pgx.Tx) ([]module.Identity, error)
	AddDevice(ctx context.Context, user types.IDV7, p module.AddDeviceParams, tx ...pgx.Tx) (module.Device, error)
	RevokeDevice(ctx context.Context, user, id types.IDV7, tx ...pgx.Tx) error
	Backup(ctx context.Context, user types.IDV7) (module.Backup, error)
	BackupPolicy(ctx context.Context, user types.IDV7) (module.PasswordPolicy, error)
	SetBackup(ctx context.Context, user types.IDV7, p module.BackupParams, tx ...pgx.Tx) (module.Backup, error)
	RewrapBackup(ctx context.Context, user types.IDV7, p module.PasswordWrapParams) (module.Backup, error)
	DeleteBackup(ctx context.Context, user types.IDV7, tx ...pgx.Tx) error
	AddBackupChunk(ctx context.Context, user types.IDV7, p module.ChunkParams, tx ...pgx.Tx) (module.BackupChunk, error)
	BackupChunks(ctx context.Context, user types.IDV7, after *types.IDV7, limit int32) (module.BackupChunks, error)
	Restored(ctx context.Context, user, device types.IDV7, tx ...pgx.Tx) error
	AddKeyPackages(
		ctx context.Context,
		user, device types.IDV7,
		packages [][]byte,
		lastResort []byte,
		tx ...pgx.Tx,
	) (int64, error)
	KeyPackagesCount(ctx context.Context, user, device types.IDV7) (int64, error)
	ClaimKeyPackages(
		ctx context.Context,
		actor types.IDV7,
		users []types.IDV7,
		tx ...pgx.Tx,
	) ([]module.ClaimedKeyPackage, error)
	OpenLink(ctx context.Context, user types.IDV7, publicKey []byte, tx ...pgx.Tx) (module.DeviceLink, error)
	Link(ctx context.Context, user, id types.IDV7) (module.DeviceLink, error)
	AnswerLink(ctx context.Context, user, id types.IDV7, payload []byte, tx ...pgx.Tx) error
	ConsumeLink(ctx context.Context, user, id types.IDV7, tx ...pgx.Tx) ([]byte, error)
	Verify(ctx context.Context, user, peer types.IDV7, version int32, tx ...pgx.Tx) error
	Unverify(ctx context.Context, user, peer types.IDV7, tx ...pgx.Tx) error
	Verifications(ctx context.Context, user types.IDV7) ([]module.Verification, error)
}
