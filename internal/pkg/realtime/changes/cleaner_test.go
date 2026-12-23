package changes_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/testhelpers"
)

func TestInstance_CleanOnce(t *testing.T) {
	const (
		category = settings.Key("realtime")
		key      = settings.Key("changes.retention_days")
	)
	lock := func(m mocks, locked bool) {
		m.write.ExpectBegin()
		m.write.ExpectQuery("SELECT pg_try_advisory_xact_lock").WithArgs("realtime.changes").
			WillReturnRows(pgxmock.NewRows([]string{"locked"}).AddRow(locked))
	}

	t.Run("compacts, then deletes past the retention", func(t *testing.T) {
		i, m := getInstance(t)
		m.settings.EXPECT().GetUint16(mock.Anything, category, key).Return(uint16(3), nil).Once()
		lock(m, true)
		m.write.ExpectExec("-- name: CompactRealtimeChanges").WithArgs(pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("DELETE", 5))
		m.write.ExpectExec("-- name: DeleteExpiredRealtimeChanges").WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("DELETE", 7))
		m.write.ExpectCommit()
		compacted := testhelpers.WatchMetric(t, "bp_realtime_changes_compacted_total")
		expired := testhelpers.WatchMetric(t, "bp_realtime_changes_expired_total")
		i.CleanOnce()
		compacted(5)
		expired(7)
		require.NoError(t, m.write.ExpectationsWereMet())
	})

	t.Run("another server instance is at it", func(t *testing.T) {
		i, m := getInstance(t)
		m.settings.EXPECT().GetUint16(mock.Anything, category, key).Return(uint16(3), nil).Once()
		lock(m, false)
		m.write.ExpectRollback()
		i.CleanOnce()
		require.NoError(t, m.write.ExpectationsWereMet())
	})

	t.Run("an unreadable retention deletes nothing", func(t *testing.T) {
		i, m := getInstance(t)
		m.settings.EXPECT().GetUint16(mock.Anything, category, key).Return(uint16(0), assert.AnError).Once()
		i.CleanOnce()
	})
}
