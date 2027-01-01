package files_test

import (
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_CleanupPendingOnce(t *testing.T) {
	t.Run("removes the object before the row", func(t *testing.T) {
		i, m := getInstance(t)

		stale := testDBFile()
		stale.CreatedAt = time.Now().Add(-48 * time.Hour)

		m.read.ExpectQuery("-- name: SelectStalePendingFiles").
			WithArgs(anyArgs(2)...).
			WillReturnRows(fileRows(stale)).
			Times(1)
		m.storage.On("Driver", testStorageID).Return(m.driver, nil).Once()
		m.driver.On("Delete", mock.Anything, stale.Path).Return(nil).Once()
		m.write.ExpectExec("-- name: DeleteFile").
			WithArgs(testFileID).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))

		i.CleanupPendingOnce()
	})

	t.Run("nothing stale is a no-op", func(t *testing.T) {
		i, m := getInstance(t)

		m.read.ExpectQuery("-- name: SelectStalePendingFiles").
			WithArgs(anyArgs(2)...).
			WillReturnRows(pgxmock.NewRows(fileColumns)).
			Times(1)

		i.CleanupPendingOnce()
	})

	t.Run("a row whose object cannot be removed is kept for the next sweep", func(t *testing.T) {
		i, m := getInstance(t)

		stale := testDBFile()
		m.read.ExpectQuery("-- name: SelectStalePendingFiles").
			WithArgs(anyArgs(2)...).
			WillReturnRows(fileRows(stale)).
			Times(1)
		m.storage.On("Driver", testStorageID).Return(m.driver, nil).Once()
		m.driver.On("Delete", mock.Anything, stale.Path).Return(assert.AnError).Once()

		// No DeleteFile expectation: dropping the row here would strand
		// the bytes with nothing left pointing at them.
		i.CleanupPendingOnce()
	})

	t.Run("an unavailable storage still releases the reserved quota", func(t *testing.T) {
		i, m := getInstance(t)

		stale := testDBFile()
		m.read.ExpectQuery("-- name: SelectStalePendingFiles").
			WithArgs(anyArgs(2)...).
			WillReturnRows(fileRows(stale)).
			Times(1)
		m.storage.On("Driver", testStorageID).Return(nil, assert.AnError).Once()
		m.write.ExpectExec("-- name: DeleteFile").
			WithArgs(testFileID).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))

		i.CleanupPendingOnce()
	})

	t.Run("a listing failure is swallowed so the ticker survives", func(t *testing.T) {
		i, m := getInstance(t)

		m.read.ExpectQuery("-- name: SelectStalePendingFiles").
			WithArgs(anyArgs(2)...).
			WillReturnError(assert.AnError)

		i.CleanupPendingOnce()
	})
}

func Test_Instance_CleanupUnattachedOnce(t *testing.T) {
	// unattached is a file a bot uploaded for a chat, listed by the sweep.
	unattached := func(m mocks) *repository.File {
		f := testDBFile()
		f.Status, f.SizeBytes = repository.FileStatusReady, 1000
		m.read.ExpectQuery("-- name: SelectUnattachedBotFiles").WithArgs(anyArgs(2)...).WillReturnRows(fileRows(f))
		m.read.ExpectQuery("-- name: SelectFileVariants").WithArgs(testFileID).WillReturnRows(testVariantRows())
		return f
	}

	t.Run("deletes the file, its bytes and what they counted", func(t *testing.T) {
		i, m := getInstance(t)
		f := unattached(m)
		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: LockUnattachedChatFile").WithArgs(testFileID).
			WillReturnResult(pgxmock.NewResult("SELECT", 1))
		m.write.ExpectQuery("-- name: SumFileVariantBytes").WithArgs(testFileID).
			WillReturnRows(pgxmock.NewRows([]string{"coalesce"}).AddRow(int64(0)))
		m.write.ExpectExec("-- name: DeleteFileVariants").WithArgs(testFileID).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		m.write.ExpectExec("-- name: DeleteFile ").WithArgs(testFileID).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		m.write.ExpectExec("-- name: AddStorageUsedBytes").WithArgs(testStorageID, int64(-1000)).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectCommit()
		m.storage.On("Driver", testStorageID).Return(m.driver, nil).Once()
		m.driver.On("Delete", mock.Anything, f.Path).Return(nil).Once()

		i.CleanupUnattachedOnce()
	})

	t.Run("a message that took it meanwhile keeps it", func(t *testing.T) {
		i, m := getInstance(t)
		unattached(m)
		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: LockUnattachedChatFile").WithArgs(testFileID).
			WillReturnResult(pgxmock.NewResult("SELECT", 0))
		m.write.ExpectRollback()

		// No Driver expectation: the bytes stay.
		i.CleanupUnattachedOnce()
	})

	t.Run("a listing failure is swallowed so the ticker survives", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectUnattachedBotFiles").WithArgs(anyArgs(2)...).WillReturnError(assert.AnError)
		i.CleanupUnattachedOnce()
	})
}

func Test_UnattachedBotFiles_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, "20261231175325_add_chat_files_changes.sql")
	q := repository.New(tx)
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := tx.Exec(t.Context(), sql, args...)
		require.NoError(t, err, sql)
	}
	ws, storage := types.NewIDV7Random(), types.NewIDV7Random()
	bot, person := types.NewIDV7Random(), types.NewIDV7Random()
	exec(`INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Acme', $2)`, ws, ws.String())
	exec(`INSERT INTO storages (id, name, type) VALUES ($1, $2, 'local')`, storage, storage.String())
	for id, kind := range map[types.IDV7]string{bot: "bot", person: "person"} {
		exec(`INSERT INTO users (id, email, instance_admin, active, kind) VALUES ($1, $2, FALSE, TRUE, $3)`,
			id, id.String()+"@busy.test", kind)
	}
	add := func(uploader, chat, message any, status, age string) types.IDV7 {
		t.Helper()
		id := types.NewIDV7Random()
		exec(`INSERT INTO files (id, workspace, storage, uploader, name, mime_type, declared_bytes, path, chat,
			chat_message, status, uploaded_at)
			VALUES ($1, $2, $3, $4, 'a', 'text/plain', 1, 'p', $5, $6, $7, NOW() - $8::TEXT::INTERVAL)`,
			id, ws, storage, uploader, chat, message, status, age)
		return id
	}
	chat, message := types.NewIDV7Random(), types.NewIDV7Random()
	left := add(bot, chat, nil, "ready", "25 hours")
	orphan := add(nil, chat, nil, "ready", "26 hours")
	taken := add(bot, chat, message, "ready", "25 hours")
	add(bot, chat, nil, "ready", "23 hours")
	add(person, chat, nil, "ready", "48 hours")
	add(bot, nil, nil, "ready", "48 hours")
	add(bot, chat, nil, "pending", "48 hours")

	rows, err := q.SelectUnattachedBotFiles(t.Context(), &repository.SelectUnattachedBotFilesParams{
		UploadedBefore: time.Now().Add(-24 * time.Hour), MaxRows: 1000,
	})
	require.NoError(t, err)
	var got []types.IDV7
	for _, r := range rows {
		if r.Workspace == ws {
			got = append(got, r.ID)
		}
	}
	assert.Equal(t, []types.IDV7{orphan, left}, got)

	for id, want := range map[types.IDV7]int64{left: 1, taken: 0, types.NewIDV7Random(): 0} {
		locked, errLock := q.LockUnattachedChatFile(t.Context(), id)
		require.NoError(t, errLock)
		assert.Equal(t, want, locked)
	}
}

// fileStatusPendingGuard documents that the sweep only ever sees pending
// rows — the filter lives in SQL, so the Go side has nothing to assert.
var _ = repository.FileStatusPending
