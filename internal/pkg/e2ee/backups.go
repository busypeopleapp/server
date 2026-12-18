package e2ee

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrNoBackup is returned when the user has no key backup.
	ErrNoBackup = errors.New("no key backup")
	// ErrInvalidBackup is returned for a missing or too large wrapped key
	// or password parameters, or an unknown password method.
	ErrInvalidBackup = errors.New("invalid key backup")
	// ErrBackupChanged is returned for a chunk or a rewrap of a backup key
	// that was replaced since.
	ErrBackupChanged = errors.New("key backup changed")
	// ErrInvalidChunk is returned for an empty or too large backup chunk.
	ErrInvalidChunk = errors.New("invalid backup chunk")
	// ErrBackupFull is returned when a chunk would take the backup over
	// [MaxBackupSize].
	ErrBackupFull = errors.New("key backup full")
	// ErrNotWorkspaceMember is returned for a chunk of a workspace the user
	// is not an active member of.
	ErrNotWorkspaceMember = errors.New("not a member of the workspace")
)

// PasswordMethodArgon2id is the master password derivation on devices,
// the only one for now; a server-side guess limit (OPRF) may come later.
const PasswordMethodArgon2id = "argon2id"

// Backup bounds.
const (
	// MaxWrapSize bounds a wrapped backup key and the password parameters.
	MaxWrapSize = 1024
	// MaxChunkSize bounds a backup chunk.
	MaxChunkSize = 64 << 10
	// MaxBackupSize bounds the chunks of a backup, in all.
	MaxBackupSize = 256 << 20
)

// Backup is a user's key backup: the backup key wrapped by the recovery
// key and by the master password, and how many chunks it encrypts.
type Backup struct {
	User           types.IDV7
	Version        int32
	RecoveryWrap   []byte
	PasswordWrap   []byte
	PasswordMethod string
	PasswordParams []byte
	ChunksCount    int64
	SizeBytes      int64
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// BackupParams wraps a backup key: by the recovery key, and by the master
// password derived with `PasswordMethod` and its `PasswordParams`.
type BackupParams struct {
	RecoveryWrap   []byte
	PasswordWrap   []byte
	PasswordMethod string
	PasswordParams []byte
}

// PasswordWrapParams rewraps the backup key of `Version` with a new master
// password.
type PasswordWrapParams struct {
	Version        int32
	PasswordWrap   []byte
	PasswordMethod string
	PasswordParams []byte
}

// ChunkParams is a chunk a device of the user adds to the backup of
// `Version`. `Workspace` tags chunks about a workspace's private chats.
type ChunkParams struct {
	Device    types.IDV7
	Version   int32
	Workspace *types.IDV7
	Chunk     []byte
}

// BackupChunk is an encrypted chunk of a backup.
type BackupChunk struct {
	ID        types.IDV7
	Workspace *types.IDV7
	Chunk     []byte
	CreatedAt time.Time
}

// BackupChunks is a page of backup chunks, and the workspaces whose chunks
// are withheld because they turned recovery off.
type BackupChunks struct {
	Chunks   []BackupChunk
	Withheld []types.IDV7
}

// PasswordPolicy is what master passwords must meet. Devices check it,
// with the entropy of `auth.PasswordEntropyBits`: the server never sees
// master passwords.
type PasswordPolicy struct {
	MinEntropyBits int64
	// AllowCommon is always false: a common password protects nothing.
	AllowCommon bool
}

// BackupPolicy returns what the user's master password must meet: the
// strictest minimum entropy of their workspaces, since their backup is
// the same in all of them.
func (i *Instance) BackupPolicy(ctx context.Context, user types.IDV7) (PasswordPolicy, error) {
	workspaces, err := i.db.Read().GetRepository().SelectE2EEUserWorkspaces(ctx, user)
	if err != nil {
		i.logger.Warn("failed to list the user's workspaces", zap.Error(err))
		return PasswordPolicy{}, db.Error(err)
	}
	out := PasswordPolicy{MinEntropyBits: chats.DefaultMasterPasswordMinEntropy}
	if len(workspaces) > 0 {
		out.MinEntropyBits = 0
	}
	for _, w := range workspaces {
		bits, policyErr := i.policy.MasterPasswordMinEntropy(ctx, w)
		if policyErr != nil {
			return PasswordPolicy{}, policyErr
		}
		out.MinEntropyBits = max(out.MinEntropyBits, bits)
	}
	return out, nil
}

// Backup returns the user's key backup.
func (i *Instance) Backup(ctx context.Context, user types.IDV7) (Backup, error) {
	row, err := i.db.Read().GetRepository().SelectE2EEBackup(ctx, user)
	if db.IsErrNotFound(err) {
		return Backup{}, ErrNoBackup
	}
	if err != nil {
		i.logger.Warn("failed to read key backup", zap.Error(err))
		return Backup{}, db.Error(err)
	}
	return backupFromDB(row), nil
}

// SetBackup sets the user's backup key, wrapped twice. A new backup key
// replaces the previous one, whose chunks go: devices upload theirs again.
func (i *Instance) SetBackup(ctx context.Context, user types.IDV7, p BackupParams, tx ...pgx.Tx) (Backup, error) {
	if !validWrap(p.RecoveryWrap) || !validPassword(p.PasswordWrap, p.PasswordMethod, p.PasswordParams) {
		return Backup{}, ErrInvalidBackup
	}
	ownTx, txs, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return Backup{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := i.db.Write().GetRepository().WithTx(txs[0])

	identity, err := i.currentIdentity(ctx, q, user)
	if err != nil {
		return Backup{}, err
	}
	if err = q.DeleteE2EEBackupChunks(ctx, user); err != nil {
		i.logger.Warn("failed to drop backup chunks", zap.Error(err))
		return Backup{}, db.Error(err)
	}
	row, err := q.UpsertE2EEBackup(ctx, &repository.UpsertE2EEBackupParams{
		UserID:         user,
		RecoveryWrap:   p.RecoveryWrap,
		PasswordWrap:   p.PasswordWrap,
		PasswordMethod: p.PasswordMethod,
		PasswordParams: p.PasswordParams,
	})
	if err != nil {
		i.logger.Warn("failed to set key backup", zap.Error(err))
		return Backup{}, db.Error(err)
	}
	if err = i.publish(ctx, txs[0], user, identity.Version, messages.E2EEBackupSet, nil); err != nil {
		return Backup{}, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Backup{}, err
	}
	KeysBackupsTotal.Inc("stored")
	return backupFromDB(row), nil
}

// RewrapBackup changes the master password: it rewraps the backup key
// only, chunks and recovery key unchanged.
func (i *Instance) RewrapBackup(ctx context.Context, user types.IDV7, p PasswordWrapParams) (Backup, error) {
	if !validPassword(p.PasswordWrap, p.PasswordMethod, p.PasswordParams) {
		return Backup{}, ErrInvalidBackup
	}
	q := i.db.Write().GetRepository()
	row, err := q.UpdateE2EEBackupPassword(ctx, &repository.UpdateE2EEBackupPasswordParams{
		PasswordWrap:   p.PasswordWrap,
		PasswordMethod: p.PasswordMethod,
		PasswordParams: p.PasswordParams,
		UserID:         user,
		Version:        p.Version,
	})
	if db.IsErrNotFound(err) {
		return Backup{}, i.backupMismatch(ctx, q, user)
	}
	if err != nil {
		i.logger.Warn("failed to rewrap key backup", zap.Error(err))
		return Backup{}, db.Error(err)
	}
	return backupFromDB(row), nil
}

// DeleteBackup deletes the user's key backup and its chunks.
func (i *Instance) DeleteBackup(ctx context.Context, user types.IDV7, tx ...pgx.Tx) error {
	ownTx, txs, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := i.db.Write().GetRepository().WithTx(txs[0])

	n, err := q.DeleteE2EEBackup(ctx, user)
	if err != nil {
		i.logger.Warn("failed to delete key backup", zap.Error(err))
		return db.Error(err)
	}
	if n == 0 {
		return ErrNoBackup
	}
	identity, err := i.currentIdentity(ctx, q, user)
	if err != nil {
		return err
	}
	if err = i.publish(ctx, txs[0], user, identity.Version, messages.E2EEBackupRemoved, nil); err != nil {
		return err
	}
	return db.CommitIfOwned(ctx, &ownTx)
}

// AddBackupChunk appends a chunk to the user's backup, from one of their
// devices, within [MaxBackupSize]. A chunk tagged with a workspace needs
// the user to be an active member of it.
func (i *Instance) AddBackupChunk(ctx context.Context, user types.IDV7, p ChunkParams, tx ...pgx.Tx) (
	BackupChunk,
	error,
) {
	if len(p.Chunk) == 0 || len(p.Chunk) > MaxChunkSize {
		return BackupChunk{}, ErrInvalidChunk
	}
	ownTx, txs, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return BackupChunk{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := i.db.Write().GetRepository().WithTx(txs[0])

	if err = i.requireOwnDevice(ctx, q, user, p.Device); err != nil {
		return BackupChunk{}, err
	}
	if err = i.requireWorkspace(ctx, q, user, p.Workspace); err != nil {
		return BackupChunk{}, err
	}
	_, err = q.ReserveE2EEBackupChunk(ctx, &repository.ReserveE2EEBackupChunkParams{
		Size: int64(len(p.Chunk)), UserID: user, Version: p.Version, MaxSize: MaxBackupSize,
	})
	if db.IsErrNotFound(err) {
		if err = i.backupMismatch(ctx, q, user, p.Version); err == nil {
			err = ErrBackupFull
		}
		return BackupChunk{}, err
	}
	if err != nil {
		i.logger.Warn("failed to count backup chunk", zap.Error(err))
		return BackupChunk{}, db.Error(err)
	}
	row, err := q.InsertE2EEBackupChunk(ctx, &repository.InsertE2EEBackupChunkParams{
		UserID: user, Workspace: types.NewNullIDV7FromIDV7(p.Workspace), Chunk: p.Chunk,
	})
	if err != nil {
		i.logger.Warn("failed to store backup chunk", zap.Error(err))
		return BackupChunk{}, db.Error(err)
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return BackupChunk{}, err
	}
	return chunkFromDB(row), nil
}

// BackupChunks lists the user's backup chunks after `after`, oldest first.
// Chunks of workspaces the user left, or that turned recovery off, are
// withheld; the latter are listed so clients can say why.
func (i *Instance) BackupChunks(ctx context.Context, user types.IDV7, after *types.IDV7, limit int32) (
	BackupChunks,
	error,
) {
	q := i.db.Read().GetRepository()
	workspaces, err := q.SelectE2EEBackupWorkspaces(ctx, user)
	if err != nil {
		i.logger.Warn("failed to list backup workspaces", zap.Error(err))
		return BackupChunks{}, db.Error(err)
	}
	allowed := make([]types.IDV7, 0, len(workspaces))
	var withheld []types.IDV7
	for _, w := range workspaces {
		enabled, recoveryErr := i.policy.RecoveryEnabled(ctx, w)
		if recoveryErr != nil {
			return BackupChunks{}, recoveryErr
		}
		if enabled {
			allowed = append(allowed, w)
		} else {
			withheld = append(withheld, w)
		}
	}
	rows, err := q.SelectE2EEBackupChunks(ctx, &repository.SelectE2EEBackupChunksParams{
		UserID: user, After: types.NewNullIDV7FromIDV7(after), Workspaces: allowed, MaxRows: limit,
	})
	if err != nil {
		i.logger.Warn("failed to list backup chunks", zap.Error(err))
		return BackupChunks{}, db.Error(err)
	}
	out := BackupChunks{Chunks: make([]BackupChunk, 0, len(rows)), Withheld: withheld}
	for _, r := range rows {
		out.Chunks = append(out.Chunks, chunkFromDB(r))
	}
	return out, nil
}

// Restored tells the user's contacts that a device of theirs restored the
// account from the backup, every other device being lost: their private
// chats get a notice.
func (i *Instance) Restored(ctx context.Context, user, device types.IDV7, tx ...pgx.Tx) error {
	ownTx, txs, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := i.db.Write().GetRepository().WithTx(txs[0])

	if err = i.requireOwnDevice(ctx, q, user, device); err != nil {
		return err
	}
	if _, err = q.SelectE2EEBackup(ctx, user); db.IsErrNotFound(err) {
		return ErrNoBackup
	} else if err != nil {
		i.logger.Warn("failed to read key backup", zap.Error(err))
		return db.Error(err)
	}
	identity, err := i.currentIdentity(ctx, q, user)
	if err != nil {
		return err
	}
	if err = i.publish(ctx, txs[0], user, identity.Version, messages.E2EEAccountRestored, &device); err != nil {
		return err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return err
	}
	KeysBackupsTotal.Inc("restored")
	return nil
}

// backupMismatch tells why the backup of `version` was not found: none at
// all, or another version. nil when it matches (the caller decides).
func (i *Instance) backupMismatch(
	ctx context.Context,
	q repository.TXQuerier,
	user types.IDV7,
	version ...int32,
) error {
	row, err := q.SelectE2EEBackup(ctx, user)
	if db.IsErrNotFound(err) {
		return ErrNoBackup
	}
	if err != nil {
		i.logger.Warn("failed to read key backup", zap.Error(err))
		return db.Error(err)
	}
	if len(version) == 0 || row.Version != version[0] {
		return ErrBackupChanged
	}
	return nil
}

// requireWorkspace refuses a chunk tagged with a workspace the user is not
// an active member of.
func (i *Instance) requireWorkspace(ctx context.Context, q repository.TXQuerier, user types.IDV7, w *types.IDV7) error {
	if w == nil {
		return nil
	}
	member, err := q.IsE2EEWorkspaceMember(ctx, &repository.IsE2EEWorkspaceMemberParams{UserID: user, Workspace: *w})
	if err != nil {
		i.logger.Warn("failed to check workspace membership", zap.Error(err))
		return db.Error(err)
	}
	if !member {
		return ErrNotWorkspaceMember
	}
	return nil
}

func backupFromDB(r *repository.E2eeBackup) Backup {
	return Backup{
		User:           r.User,
		Version:        r.Version,
		RecoveryWrap:   r.RecoveryWrap,
		PasswordWrap:   r.PasswordWrap,
		PasswordMethod: r.PasswordMethod,
		PasswordParams: r.PasswordParams,
		ChunksCount:    r.ChunksCount,
		SizeBytes:      r.SizeBytes,
		CreatedAt:      r.CreatedAt,
		UpdatedAt:      r.UpdatedAt,
	}
}

func chunkFromDB(r *repository.E2eeBackupChunk) BackupChunk {
	c := BackupChunk{ID: r.ID, Chunk: r.Chunk, CreatedAt: r.CreatedAt}
	if r.Workspace.Valid {
		c.Workspace = new(r.Workspace.IDV7)
	}
	return c
}

func validWrap(b []byte) bool {
	return len(b) > 0 && len(b) <= MaxWrapSize
}

func validPassword(wrap []byte, method string, params []byte) bool {
	return validWrap(wrap) && method == PasswordMethodArgon2id && validWrap(params)
}
