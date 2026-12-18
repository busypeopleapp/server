package documents_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
)

func Test_Instance_CleanupBlocksOnce(t *testing.T) {
	t.Run("happy path runs the delete with a recent cutoff", func(t *testing.T) {
		// The cutoff is `time.Now().Add(-1h)` and computed inside the
		// method; pgxmock.AnyArg keeps the assertion stable while
		// still pinning that exactly one DELETE is issued.
		i, m := getInstance(t)
		m.write.ExpectExec("-- name: DeleteOrphanedDocumentBlocks").
			WithArgs(pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("DELETE", 3))

		i.CleanupBlocksOnce()
	})

	t.Run("db error is logged and swallowed", func(t *testing.T) {
		// The cleaner deliberately keeps the loop alive on errors —
		// the only observable effect of a failure is the log line.
		i, m := getInstance(t)
		m.write.ExpectExec("-- name: DeleteOrphanedDocumentBlocks").
			WithArgs(pgxmock.AnyArg()).
			WillReturnError(assert.AnError)

		// Must not panic / propagate.
		i.CleanupBlocksOnce()
	})
}
