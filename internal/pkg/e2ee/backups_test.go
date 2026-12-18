package e2ee_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/e2ee"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

var (
	backupColumns = []string{
		"user", "version", "recovery_wrap", "password_wrap", "password_method", "password_params",
		"chunks_count", "size_bytes", "created_at", "updated_at",
	}
	chunkColumns = []string{"id", "user", "workspace", "chunk", "created_at"}
)

func backupRow(conn pgxmock.PgxConnIface, user types.IDV7, version int32) *pgxmock.Rows {
	return conn.NewRows(backupColumns).AddRow(user, version, []byte("r"), []byte("p"), e2ee.PasswordMethodArgon2id,
		[]byte("salt"), int64(0), int64(0), time.Now(), time.Now())
}

func ownDevice(conn pgxmock.PgxConnIface, id, user types.IDV7) {
	conn.ExpectQuery("-- name: SelectE2EEDevice :one").WithArgs(id).WillReturnRows(conn.NewRows(deviceColumns).
		AddRow(id, user, "laptop", []byte("c"), []byte("s"), int32(1), time.Now(), pgtype.Timestamptz{}))
}

func TestInstance_SetBackup(t *testing.T) {
	user := types.NewIDV7Random()
	params := e2ee.BackupParams{RecoveryWrap: []byte("r"), PasswordWrap: []byte("p"),
		PasswordMethod: e2ee.PasswordMethodArgon2id, PasswordParams: []byte("salt")}

	t.Run("wraps are required, the method known", func(t *testing.T) {
		i, _ := getInstance(t)
		p := params
		p.PasswordMethod = "md5"
		_, err := i.SetBackup(t.Context(), user, p)
		require.ErrorIs(t, err, e2ee.ErrInvalidBackup)
		p = params
		p.RecoveryWrap = make([]byte, e2ee.MaxWrapSize+1)
		_, err = i.SetBackup(t.Context(), user, p)
		require.ErrorIs(t, err, e2ee.ErrInvalidBackup)
	})

	t.Run("a backup needs an identity", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectE2EEIdentity").WithArgs(user).WillReturnError(errNoRows)
		m.write.ExpectRollback()
		_, err := i.SetBackup(t.Context(), user, params)
		require.ErrorIs(t, err, e2ee.ErrNoIdentity)
	})

	t.Run("a new backup key drops the previous chunks", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectE2EEIdentity").WithArgs(user).
			WillReturnRows(identityRow(m.write, user, make([]byte, 32), 1))
		m.write.ExpectExec("-- name: DeleteE2EEBackupChunks").WithArgs(user).
			WillReturnResult(pgxmock.NewResult("DELETE", 3))
		m.write.ExpectQuery("-- name: UpsertE2EEBackup").
			WithArgs(user, []byte("r"), []byte("p"), e2ee.PasswordMethodArgon2id, []byte("salt")).
			WillReturnRows(backupRow(m.write, user, 2))
		expectPublished(m, messages.E2EEBackupSet)
		m.write.ExpectCommit()
		stored := testhelpers.WatchMetric(t, "bp_e2ee_keys_backups_total", "op", "stored")
		b, err := i.SetBackup(t.Context(), user, params)
		require.NoError(t, err)
		stored(1)
		assert.Equal(t, int32(2), b.Version)
	})
}

func TestInstance_DeleteBackup(t *testing.T) {
	user := types.NewIDV7Random()

	t.Run("a deleted backup is announced", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: DeleteE2EEBackup").WithArgs(user).WillReturnResult(pgxmock.NewResult("DELETE", 1))
		m.write.ExpectQuery("-- name: SelectE2EEIdentity").WithArgs(user).
			WillReturnRows(identityRow(m.write, user, make([]byte, 32), 3))
		expectPublished(m, messages.E2EEBackupRemoved)
		m.write.ExpectCommit()
		require.NoError(t, i.DeleteBackup(t.Context(), user))
	})

	t.Run("no backup to delete", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: DeleteE2EEBackup").WithArgs(user).WillReturnResult(pgxmock.NewResult("DELETE", 0))
		m.write.ExpectRollback()
		require.ErrorIs(t, i.DeleteBackup(t.Context(), user), e2ee.ErrNoBackup)
	})
}

func TestInstance_RewrapBackup(t *testing.T) {
	user := types.NewIDV7Random()
	p := e2ee.PasswordWrapParams{Version: 1, PasswordWrap: []byte("p2"), PasswordMethod: e2ee.PasswordMethodArgon2id,
		PasswordParams: []byte("salt2")}

	t.Run("a replaced backup key is not rewrapped", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectQuery("-- name: UpdateE2EEBackupPassword").WithArgs(anyArgs(5)...).WillReturnError(errNoRows)
		m.write.ExpectQuery("-- name: SelectE2EEBackup").WithArgs(user).WillReturnRows(backupRow(m.write, user, 2))
		_, err := i.RewrapBackup(t.Context(), user, p)
		require.ErrorIs(t, err, e2ee.ErrBackupChanged)

		m.write.ExpectQuery("-- name: UpdateE2EEBackupPassword").WithArgs(anyArgs(5)...).WillReturnError(errNoRows)
		m.write.ExpectQuery("-- name: SelectE2EEBackup").WithArgs(user).WillReturnError(errNoRows)
		_, err = i.RewrapBackup(t.Context(), user, p)
		require.ErrorIs(t, err, e2ee.ErrNoBackup)
	})

	t.Run("the password wrap changes", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectQuery("-- name: UpdateE2EEBackupPassword").
			WithArgs([]byte("p2"), e2ee.PasswordMethodArgon2id, []byte("salt2"), user, int32(1)).
			WillReturnRows(backupRow(m.write, user, 1))
		_, err := i.RewrapBackup(t.Context(), user, p)
		require.NoError(t, err)
	})
}

func TestInstance_AddBackupChunk(t *testing.T) {
	user, device, ws := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("an empty or too large chunk is refused", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.AddBackupChunk(t.Context(), user, e2ee.ChunkParams{Device: device, Version: 1})
		require.ErrorIs(t, err, e2ee.ErrInvalidChunk)
		_, err = i.AddBackupChunk(t.Context(), user, e2ee.ChunkParams{Device: device, Version: 1,
			Chunk: make([]byte, e2ee.MaxChunkSize+1)})
		require.ErrorIs(t, err, e2ee.ErrInvalidChunk)
	})

	t.Run("a workspace the user left is refused", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		ownDevice(m.write, device, user)
		m.write.ExpectQuery("-- name: IsE2EEWorkspaceMember").WithArgs(user, ws).
			WillReturnRows(m.write.NewRows([]string{"exists"}).AddRow(false))
		m.write.ExpectRollback()
		_, err := i.AddBackupChunk(t.Context(), user, e2ee.ChunkParams{Device: device, Version: 1, Workspace: &ws,
			Chunk: []byte("k")})
		require.ErrorIs(t, err, e2ee.ErrNotWorkspaceMember)
	})

	t.Run("a stale version or a full backup is refused", func(t *testing.T) {
		i, m := getInstance(t)
		for _, c := range []struct {
			current int32
			err     error
		}{{2, e2ee.ErrBackupChanged}, {1, e2ee.ErrBackupFull}} {
			m.write.ExpectBegin()
			ownDevice(m.write, device, user)
			m.write.ExpectQuery("-- name: ReserveE2EEBackupChunk").WithArgs(int64(1), user, int32(1),
				int64(e2ee.MaxBackupSize)).WillReturnError(errNoRows)
			m.write.ExpectQuery("-- name: SelectE2EEBackup").
				WithArgs(user).
				WillReturnRows(backupRow(m.write, user, c.current))
			m.write.ExpectRollback()
			_, err := i.AddBackupChunk(
				t.Context(),
				user,
				e2ee.ChunkParams{Device: device, Version: 1, Chunk: []byte("k")},
			)
			require.ErrorIs(t, err, c.err)
		}
	})

	t.Run("a device appends a chunk of a workspace", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		ownDevice(m.write, device, user)
		m.write.ExpectQuery("-- name: IsE2EEWorkspaceMember").WithArgs(user, ws).
			WillReturnRows(m.write.NewRows([]string{"exists"}).AddRow(true))
		m.write.ExpectQuery("-- name: ReserveE2EEBackupChunk").WithArgs(int64(1), user, int32(1),
			int64(e2ee.MaxBackupSize)).WillReturnRows(backupRow(m.write, user, 1))
		m.write.ExpectQuery("-- name: InsertE2EEBackupChunk").
			WithArgs(user, types.NewNullIDV7FromIDV7(&ws), []byte("k")).
			WillReturnRows(m.write.NewRows(chunkColumns).
				AddRow(types.NewIDV7Random(), user, types.NewNullIDV7FromIDV7(&ws), []byte("k"), time.Now()))
		m.write.ExpectCommit()
		c, err := i.AddBackupChunk(t.Context(), user, e2ee.ChunkParams{Device: device, Version: 1, Workspace: &ws,
			Chunk: []byte("k")})
		require.NoError(t, err)
		assert.Equal(t, &ws, c.Workspace)
	})
}

func TestInstance_BackupChunks(t *testing.T) {
	user, open, closed := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("chunks of workspaces without recovery are withheld", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectE2EEBackupWorkspaces").WithArgs(user).
			WillReturnRows(m.read.NewRows([]string{"workspace"}).AddRow(open).AddRow(closed))
		m.policy.On("RecoveryEnabled", mock.Anything, open).Return(true, nil).Once()
		m.policy.On("RecoveryEnabled", mock.Anything, closed).Return(false, nil).Once()
		m.read.ExpectQuery("-- name: SelectE2EEBackupChunks").
			WithArgs(user, types.NullIDV7{}, []types.IDV7{open}, int32(100)).
			WillReturnRows(m.read.NewRows(chunkColumns).
				AddRow(types.NewIDV7Random(), user, types.NullIDV7{}, []byte("signing"), time.Now()).
				AddRow(types.NewIDV7Random(), user, types.NewNullIDV7FromIDV7(&open), []byte("k"), time.Now()))
		out, err := i.BackupChunks(t.Context(), user, nil, 100)
		require.NoError(t, err)
		assert.Len(t, out.Chunks, 2)
		assert.Equal(t, []types.IDV7{closed}, out.Withheld)
	})
}

func TestInstance_Restored(t *testing.T) {
	user, device := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("without a backup there is nothing restored", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		ownDevice(m.write, device, user)
		m.write.ExpectQuery("-- name: SelectE2EEBackup").WithArgs(user).WillReturnError(errNoRows)
		m.write.ExpectRollback()
		require.ErrorIs(t, i.Restored(t.Context(), user, device), e2ee.ErrNoBackup)
	})

	t.Run("a restore is announced", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		ownDevice(m.write, device, user)
		m.write.ExpectQuery("-- name: SelectE2EEBackup").WithArgs(user).WillReturnRows(backupRow(m.write, user, 1))
		m.write.ExpectQuery("-- name: SelectE2EEIdentity").WithArgs(user).
			WillReturnRows(identityRow(m.write, user, make([]byte, 32), 1))
		expectPublished(m, messages.E2EEAccountRestored)
		m.write.ExpectCommit()
		restored := testhelpers.WatchMetric(t, "bp_e2ee_keys_backups_total", "op", "restored")
		require.NoError(t, i.Restored(t.Context(), user, device))
		restored(1)
	})
}

func anyArgs(n int) []any {
	out := make([]any, n)
	for j := range out {
		out[j] = pgxmock.AnyArg()
	}
	return out
}

func TestInstance_BackupPolicy(t *testing.T) {
	user, a, b := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("the strictest workspace sets the minimum", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectE2EEUserWorkspaces").WithArgs(user).
			WillReturnRows(m.read.NewRows([]string{"workspace"}).AddRow(a).AddRow(b))
		m.policy.On("MasterPasswordMinEntropy", mock.Anything, a).Return(int64(60), nil).Once()
		m.policy.On("MasterPasswordMinEntropy", mock.Anything, b).Return(int64(90), nil).Once()
		p, err := i.BackupPolicy(t.Context(), user)
		require.NoError(t, err)
		assert.Equal(t, int64(90), p.MinEntropyBits)
		assert.False(t, p.AllowCommon)
	})

	t.Run("without a workspace, the default", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectE2EEUserWorkspaces").WithArgs(user).
			WillReturnRows(m.read.NewRows([]string{"workspace"}))
		p, err := i.BackupPolicy(t.Context(), user)
		require.NoError(t, err)
		assert.Equal(t, int64(chats.DefaultMasterPasswordMinEntropy), p.MinEntropyBits)
	})
}
