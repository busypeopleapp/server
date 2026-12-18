package files_test

import (
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"busypeople.tech/server/internal/pkg/db/repository"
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

// fileStatusPendingGuard documents that the sweep only ever sees pending
// rows — the filter lives in SQL, so the Go side has nothing to assert.
var _ = repository.FileStatusPending
