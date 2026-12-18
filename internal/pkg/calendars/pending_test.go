package calendars_test

import (
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_PendingInvitations(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	t.Run("180 days back to 366 ahead, one query", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		m.read.ExpectQuery("-- name: CountPendingInvitations").
			WithArgs(ws, me, now.Add(calendars.MaxRange), now.AddDate(0, 0, -180)).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(3)))
		n, err := i.PendingInvitations(t.Context(), ws, me, now)
		require.NoError(t, err)
		assert.Equal(t, int64(3), n)
	})

	t.Run("none when calendars are off, without an error", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, false)
		n, err := i.PendingInvitations(t.Context(), ws, me, now)
		require.NoError(t, err)
		assert.Zero(t, n)
	})
}
