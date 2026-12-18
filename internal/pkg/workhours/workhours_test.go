package workhours_test

import (
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func TestInstance_Check(t *testing.T) {
	ws, me, boss := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("nothing restricted, nothing checked", func(t *testing.T) {
		i, m := getInstance(t)
		restricts(m, ws, workhours.WorkspaceRestrictChat, false)
		require.NoError(t, i.Check(t.Context(), ws, me, workhours.Chat))
	})

	t.Run("exempt members are not restricted", func(t *testing.T) {
		i, m := getInstance(t)
		restricts(m, ws, workhours.WorkspaceRestrictCalls, true)
		expectStored(t, m, ws, map[time.Weekday][]workhours.Range{}, boss) // nothing worked at all
		require.NoError(t, i.Check(t.Context(), ws, boss, workhours.Calls))
	})

	t.Run("a day not worked refuses", func(t *testing.T) {
		i, m := getInstance(t)
		restricts(m, ws, workhours.WorkspaceRestrictChat, true)
		expectStored(t, m, ws, map[time.Weekday][]workhours.Range{})
		timeZone(m, ws, "Europe/Paris")
		refused := testhelpers.WatchMetric(t, "bp_workhours_refusals_total", "feature", "chat")
		require.ErrorIs(t, i.Check(t.Context(), ws, me, workhours.Chat), workhours.ErrOutsideWorkHours)
		refused(1)
	})
}

func TestInstance_CheckEvent(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	paris, err := time.LoadLocation("Europe/Paris")
	require.NoError(t, err)
	monday := func(hour int) time.Time { return time.Date(2026, 11, 23, hour, 0, 0, 0, paris) }

	t.Run("all-day events are always allowed", func(t *testing.T) {
		i, _ := getInstance(t)
		require.NoError(t, i.CheckEvent(t.Context(), ws, me, monday(0), monday(24), true))
	})

	check := func(t *testing.T, start, end time.Time) error {
		t.Helper()
		i, m := getInstance(t)
		restricts(m, ws, workhours.WorkspaceRestrictCalendar, true)
		expectStored(t, m, ws, nil) // the default: Monday to Friday, 8:00 to 20:00
		timeZone(m, ws, "Europe/Paris")
		return i.CheckEvent(t.Context(), ws, me, start, end, false)
	}

	t.Run("within working hours", func(t *testing.T) {
		require.NoError(t, check(t, monday(9), monday(10)))
	})

	t.Run("past the end of the day", func(t *testing.T) {
		require.ErrorIs(t, check(t, monday(19), monday(21)), workhours.ErrOutsideWorkHours)
	})

	t.Run("over several days, always allowed", func(t *testing.T) {
		require.NoError(t, check(t, monday(22), monday(24+9)))
	})
}

func TestInstance_Set(t *testing.T) {
	ws, admin, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	lunch := workhours.Schedule{}
	lunch[time.Monday] = []workhours.Range{{Start: 480, End: 720}, {Start: 840, End: 1200}}

	t.Run("exempt members must be members", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaces.On("ActiveMembersIn", mock.Anything, ws, []types.IDV7{other}).Return([]types.IDV7{}, nil).Once()
		_, err := i.Set(t.Context(), ws, lunch, []types.IDV7{other}, admin)
		require.ErrorIs(t, err, workhours.ErrInvalidExempt)
	})

	t.Run("a bad schedule", func(t *testing.T) {
		i, _ := getInstance(t)
		bad := workhours.Schedule{}
		bad[time.Monday] = []workhours.Range{{Start: 600, End: 500}}
		_, err := i.Set(t.Context(), ws, bad, nil, admin)
		require.ErrorIs(t, err, workhours.ErrInvalidSchedule)
	})

	t.Run("set, logged, and read back", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: UpsertWorkHours").WithArgs(ws, types.NewNullIDV7FromIDV7(&admin)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectExec("-- name: DeleteWorkHoursRanges").WithArgs(ws).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		for _, r := range lunch[time.Monday] {
			m.write.ExpectExec("-- name: InsertWorkHoursRange").
				WithArgs(ws, int16(1), db.FromClock(time.Duration(r.Start)*time.Minute),
					db.FromClock(time.Duration(r.End)*time.Minute)).
				WillReturnResult(pgxmock.NewResult("INSERT", 1))
		}
		m.write.ExpectExec("-- name: ReplaceWorkHoursExempt").WithArgs(ws, []types.IDV7{}).
			WillReturnResult(pgxmock.NewResult("INSERT", 0))
		m.adminLogs.On("Create", mock.Anything, mock.MatchedBy(func(p adminlogs.CreateParams) bool {
			return p.Metadata["setting"] == "work_hours"
		}), mock.Anything).Return(&adminlogs.AdminLog{}, nil).Once()
		m.write.ExpectCommit()
		m.store.On("Delete", mock.Anything, "work_hours:"+ws.String()).Return().Once()
		expectStored(t, m, ws, map[time.Weekday][]workhours.Range{time.Monday: lunch[time.Monday]})
		timeZone(m, ws, "Europe/Paris")
		m.workspaceSettings.On("Bool", mock.Anything, ws, mock.Anything).Return(false, nil).Times(3)

		got, err := i.Set(t.Context(), ws, lunch, nil, admin)
		require.NoError(t, err)
		assert.Equal(t, "Europe/Paris", got.TimeZone)
		assert.Equal(t, lunch[time.Monday], got.Schedule[time.Monday])
		assert.False(t, got.Restricted[workhours.Calendar])
	})
}
