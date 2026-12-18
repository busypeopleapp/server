package cleaner_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_CleanupOnce(t *testing.T) {
	const (
		settingsCategory = settings.Key("broker")
		settingsKey      = settings.Key("outbox.retention_days")
	)

	t.Run("happy path deletes rows older than retention", func(t *testing.T) {
		i, m := getInstance(t)

		m.settings.EXPECT().
			GetUint16(mock.Anything, settingsCategory, settingsKey).
			Return(uint16(30), nil).Once()
		// The cutoff is computed inside CleanupOnce as
		// `time.Now().Add(-30*24h)` — we don't pin the exact value
		// here, only that exactly one DeleteOutboxBefore exec runs.
		m.write.ExpectExec("-- name: DeleteOutboxBefore").
			WithArgs(pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("DELETE", 12))

		deleted := testhelpers.WatchMetric(t, "bp_broker_cleaner_deleted_total")
		i.CleanupOnce()
		deleted(12)
	})

	t.Run("settings error logs and skips delete", func(t *testing.T) {
		i, m := getInstance(t)

		m.settings.EXPECT().
			GetUint16(mock.Anything, settingsCategory, settingsKey).
			Return(uint16(0), assert.AnError).Once()
		// No m.write.ExpectExec → proves no delete is issued.

		i.CleanupOnce()
	})

	t.Run("retention 0 is treated as no-op", func(t *testing.T) {
		// Defensive: validator forbids 0 today, but a stale DB row
		// could still hold 0 if the validator ever loosens. We must
		// NOT delete every published / fatal row in that case.
		i, m := getInstance(t)

		m.settings.EXPECT().
			GetUint16(mock.Anything, settingsCategory, settingsKey).
			Return(uint16(0), nil).Once()

		i.CleanupOnce()
	})

	t.Run("delete error logs and returns", func(t *testing.T) {
		i, m := getInstance(t)

		m.settings.EXPECT().
			GetUint16(mock.Anything, settingsCategory, settingsKey).
			Return(uint16(30), nil).Once()
		m.write.ExpectExec("-- name: DeleteOutboxBefore").
			WithArgs(pgxmock.AnyArg()).
			WillReturnError(assert.AnError)

		i.CleanupOnce()
	})
}
