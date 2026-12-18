package chats_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
)

func TestInstance_MaintainPartitions(t *testing.T) {
	t.Run("creates partitions ahead, drops old change log months and checks catch-alls", func(t *testing.T) {
		i, m := getInstance(t)
		m.settings.On("GetInt64", mock.Anything, chats.SettingsCategory, chats.SettingsEventsRetentionMonthsCap).
			Return(int64(12), nil).Once()

		m.write.ExpectBegin()
		m.write.ExpectQuery("SELECT pg_try_advisory_xact_lock").WithArgs("chats.partitions").
			WillReturnRows(pgxmock.NewRows([]string{"locked"}).AddRow(true))
		m.write.ExpectExec("SET LOCAL client_min_messages").WillReturnResult(pgxmock.NewResult("SET", 0))
		m.write.ExpectExec("SELECT chats_ensure_partitions").WithArgs(chats.PartitionsAhead).
			WillReturnResult(pgxmock.NewResult("SELECT", 1))
		m.write.ExpectQuery("SELECT chats_drop_partitions_before").WithArgs(int64(12)).
			WillReturnRows(pgxmock.NewRows([]string{"dropped"}).AddRow(1))
		for range 5 {
			m.write.ExpectQuery("SELECT EXISTS").WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(false))
		}
		m.write.ExpectCommit()

		ran, err := i.MaintainPartitions(t.Context())
		require.NoError(t, err)
		assert.True(t, ran)
	})

	t.Run("skips when another instance runs it", func(t *testing.T) {
		i, m := getInstance(t)
		m.settings.On("GetInt64", mock.Anything, chats.SettingsCategory, chats.SettingsEventsRetentionMonthsCap).
			Return(int64(12), nil).Once()
		m.write.ExpectBegin()
		m.write.ExpectQuery("SELECT pg_try_advisory_xact_lock").WithArgs("chats.partitions").
			WillReturnRows(pgxmock.NewRows([]string{"locked"}).AddRow(false))
		m.write.ExpectRollback()

		ran, err := i.MaintainPartitions(t.Context())
		require.NoError(t, err)
		assert.False(t, ran)
	})

	t.Run("a failed creation rolls back", func(t *testing.T) {
		i, m := getInstance(t)
		m.settings.On("GetInt64", mock.Anything, chats.SettingsCategory, chats.SettingsEventsRetentionMonthsCap).
			Return(int64(12), nil).Once()
		m.write.ExpectBegin()
		m.write.ExpectQuery("SELECT pg_try_advisory_xact_lock").WithArgs("chats.partitions").
			WillReturnRows(pgxmock.NewRows([]string{"locked"}).AddRow(true))
		m.write.ExpectExec("SET LOCAL client_min_messages").WillReturnResult(pgxmock.NewResult("SET", 0))
		m.write.ExpectExec("SELECT chats_ensure_partitions").WithArgs(chats.PartitionsAhead).
			WillReturnError(assert.AnError)
		m.write.ExpectRollback()

		_, err := i.MaintainPartitions(t.Context())
		require.ErrorIs(t, err, assert.AnError)
	})
}
