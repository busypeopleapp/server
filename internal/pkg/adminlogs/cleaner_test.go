package adminlogs_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/testhelpers"
)

func Test_Instance_CleanupOnce(t *testing.T) {
	t.Run("happy path deletes old logs", func(t *testing.T) {
		i, m := instanceAndMocksWithRetention(t, 30)

		m.write.ExpectExec("-- name: DeleteAdminLogsBefore").
			WithArgs(pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("DELETE", 7)).
			Times(1)

		cleaned := testhelpers.WatchMetric(t, "bp_adminlogs_entries_cleaned_total")
		i.CleanupOnce()
		cleaned(7)
	})

	t.Run("no rows deleted is a noop", func(t *testing.T) {
		i, m := instanceAndMocks(t)

		m.write.ExpectExec("-- name: DeleteAdminLogsBefore").
			WithArgs(pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("DELETE", 0)).
			Times(1)

		i.CleanupOnce()
	})

	t.Run("delete failure is logged and swallowed", func(t *testing.T) {
		i, m := instanceAndMocksWithRetention(t, 30)

		m.write.ExpectExec("-- name: DeleteAdminLogsBefore").
			WithArgs(pgxmock.AnyArg()).
			WillReturnError(assert.AnError)

		i.CleanupOnce()
	})
}
