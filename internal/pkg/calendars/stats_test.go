package calendars_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_Stats(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	paris, locErr := time.LoadLocation("Europe/Paris")
	require.NoError(t, locErr)
	cal := types.NewIDV7Random()
	monday := time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC) // a Monday, as a date
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 11, 23+day, hour, minute, 0, 0, paris) }
	event := func(start, end time.Time) calendars.Event {
		return calendars.Event{Workspace: ws, ID: types.NewIDV7Random(), Calendar: cal, Title: "x",
			Start: start.UTC(), End: end.UTC(), Busy: true, TimeZone: "Europe/Paris"}
	}

	// stats answers a week of `events` and changed occurrences.
	stats := func(t *testing.T, start time.Time, events, overrides []calendars.Event) calendars.PeriodStats {
		t.Helper()
		i, m := getInstance(t)
		enabled(m, ws, true)
		m.read.ExpectQuery("-- name: SelectOwnerEventsInRange").WithArgs(anyArgs(5)...).
			WillReturnRows(eventRows(m.read, events...))
		m.read.ExpectQuery("-- name: SelectOwnerEventOverrides").WithArgs(anyArgs(5)...).
			WillReturnRows(eventRows(m.read, overrides...))
		m.read.ExpectQuery("-- name: SelectOwnerCalendars").WithArgs(ws, me).
			WillReturnRows(m.read.NewRows(calendarColumns))
		got, err := i.Stats(t.Context(), ws, calendars.PeriodWeek, start, "Europe/Paris", calendars.Actor{User: me})
		require.NoError(t, err)
		return got
	}

	t.Run("overlapping busy events count once", func(t *testing.T) {
		got := stats(t, monday, []calendars.Event{
			event(at(0, 9, 0), at(0, 10, 0)),
			event(at(0, 9, 30), at(0, 10, 30)),
		}, nil)
		assert.Equal(t, 2, got.Events)
		assert.InDelta(t, 1.5, got.Hours, 0.001)
		assert.Equal(t, []float64{1.5, 0, 0, 0, 0, 0, 0}, got.Buckets)
	})

	t.Run("a series as its occurrences really are", func(t *testing.T) {
		daily := event(at(0, 10, 0), at(0, 11, 0))
		daily.Recurrence = "FREQ=DAILY"
		daily.ExDates = []time.Time{at(1, 10, 0).UTC()} // Tuesday skipped
		moved := event(at(3, 15, 0), at(3, 16, 0))      // Wednesday's, moved to Thursday
		moved.Parent, moved.RecurrenceID = new(daily.ID), new(at(2, 10, 0).UTC())
		got := stats(t, monday, []calendars.Event{daily}, []calendars.Event{moved})
		assert.Equal(t, 6, got.Events)
		assert.InDelta(t, 6, got.Hours, 0.001)
		assert.Equal(t, []float64{1, 0, 0, 2, 1, 1, 1}, got.Buckets)
	})

	t.Run("an event across midnight is split between its days", func(t *testing.T) {
		got := stats(t, monday, []calendars.Event{event(at(0, 23, 0), at(1, 1, 0))}, nil)
		assert.Equal(t, 1, got.Events)
		assert.Equal(t, []float64{1, 1, 0, 0, 0, 0, 0}, got.Buckets)
		assert.InDelta(t, 2, got.Hours, 0.001)
	})

	t.Run("all-day, free and cancelled events", func(t *testing.T) {
		allDay := event(monday.AddDate(0, 0, 2), monday.AddDate(0, 0, 3))
		allDay.AllDay, allDay.Busy, allDay.TimeZone = true, false, "UTC"
		// Outside the week, despite the slack all-day events are read with.
		before := allDay
		before.ID, before.Start, before.End = types.NewIDV7Random(), monday.AddDate(0, 0, -1), monday
		free := event(at(4, 9, 0), at(4, 10, 0))
		free.Busy = false
		cancelled := event(at(4, 11, 0), at(4, 12, 0))
		cancelled.Status = repository.CalendarEventStatusCancelled
		got := stats(t, monday, []calendars.Event{before, allDay, free, cancelled}, nil)
		assert.Equal(t, 2, got.Events, "the all-day and the free ones")
		assert.Zero(t, got.Hours)
		assert.Equal(t, []float64{0, 0, 0, 0, 0, 0, 0}, got.Buckets)
	})

	t.Run("buckets follow local days across a change of time", func(t *testing.T) {
		// Daylight saving time ends in Paris on Sunday October 25th, 2026: a
		// 25-hour day.
		dstMonday := time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC)
		sunday := func(hour int) time.Time { return time.Date(2026, 10, 25, hour, 0, 0, 0, paris) }
		got := stats(t, dstMonday, []calendars.Event{
			event(sunday(1), sunday(4)),                  // 4 hours, the clock going back once
			event(sunday(23), sunday(23).Add(time.Hour)), // still Sunday, local time
		}, nil)
		assert.Equal(t, []float64{0, 0, 0, 0, 0, 0, 5}, got.Buckets)
		assert.InDelta(t, 5, got.Hours, 0.001)
	})

	t.Run("bad periods, time zones, and calendars off", func(t *testing.T) {
		i, m := getInstance(t)
		for _, c := range []struct {
			period calendars.Period
			start  time.Time
			tz     string
			err    error
		}{
			{calendars.PeriodMonth, monday, "Europe/Paris", calendars.ErrInvalidPeriod},
			{calendars.PeriodYear, time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), "UTC", calendars.ErrInvalidPeriod},
			{calendars.PeriodWeek, monday, "Mars/Olympus", calendars.ErrInvalidTimeZone},
		} {
			enabled(m, ws, true)
			_, err := i.Stats(t.Context(), ws, c.period, c.start, c.tz, calendars.Actor{User: me})
			require.ErrorIs(t, err, c.err)
		}
		enabled(m, ws, false)
		_, err := i.Stats(t.Context(), ws, calendars.PeriodWeek, monday, "UTC", calendars.Actor{User: me})
		require.ErrorIs(t, err, calendars.ErrDisabled)
	})
}

func TestInstance_StatsYear(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)
	enabled(m, ws, true)
	paris, err := time.LoadLocation("Europe/Paris")
	require.NoError(t, err)
	feb := calendars.Event{Workspace: ws, ID: types.NewIDV7Random(), Calendar: types.NewIDV7Random(), Title: "x",
		Start: time.Date(2026, 2, 28, 23, 0, 0, 0, paris).UTC(), End: time.Date(2026, 3, 1, 1, 30, 0, 0, paris).UTC(),
		Busy: true, TimeZone: "Europe/Paris"}
	m.read.ExpectQuery("-- name: SelectOwnerEventsInRange").WithArgs(anyArgs(5)...).
		WillReturnRows(eventRows(m.read, feb))
	m.read.ExpectQuery("-- name: SelectOwnerEventOverrides").WithArgs(anyArgs(5)...).WillReturnRows(eventRows(m.read))
	m.read.ExpectQuery("-- name: SelectOwnerCalendars").WithArgs(ws, me).WillReturnRows(m.read.NewRows(calendarColumns))
	got, err := i.Stats(t.Context(), ws, calendars.PeriodYear, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		"Europe/Paris", calendars.Actor{User: me})
	require.NoError(t, err)
	require.Len(t, got.Buckets, 12)
	assert.Equal(t, []float64{0, 1, 1.5, 0, 0, 0, 0, 0, 0, 0, 0, 0}, got.Buckets, "split between February and March")
	assert.InDelta(t, 2.5, got.Hours, 0.001)
}
