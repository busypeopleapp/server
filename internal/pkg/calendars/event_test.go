package calendars_test

import (
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// timesWith matches a list of times holding one.
type timesWith time.Time

func (w timesWith) Match(v any) bool {
	list, ok := v.([]time.Time)
	return ok && slices.ContainsFunc(list, time.Time(w).Equal)
}

func TestInstance_Events(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	t.Run("on another's private calendar, busy slots only", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		c := testCalendar{ws: ws, id: types.NewIDV7Random(), owner: &other, name: new("Work"), private: true}
		busy := calendars.Event{Workspace: ws, ID: types.NewIDV7Random(), Calendar: c.id, Title: "Interview",
			Start: day.Add(9 * time.Hour), End: day.Add(10 * time.Hour), Busy: true}
		free := busy
		free.ID, free.Busy, free.Title = types.NewIDV7Random(), false, "Lunch maybe"
		m.read.ExpectQuery("-- name: SelectCalendar :one").WithArgs(ws, c.id).WillReturnRows(c.rows(m.read))
		m.read.ExpectQuery("-- name: SelectCalendarEventsInRange").WithArgs(anyArgs(5)...).
			WillReturnRows(eventRows(m.read, busy, free))
		m.read.ExpectQuery("-- name: SelectCalendarEventOverrides").WithArgs(anyArgs(5)...).
			WillReturnRows(eventRows(m.read))

		got, err := i.Events(t.Context(), ws, c.id, day, day.Add(24*time.Hour), calendars.Actor{User: me})
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Nil(t, got[0].Details)
		assert.Equal(t, busy.Start, got[0].Start)
	})

	t.Run("ranges of up to 366 days", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		_, err := i.Events(t.Context(), ws, types.NewIDV7Random(), day, day.AddDate(2, 0, 0), calendars.Actor{User: me})
		require.ErrorIs(t, err, calendars.ErrInvalidRange)
	})
}

func TestInstance_CreateEvent(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

	t.Run("a room refusing overlaps refuses a busy event at a taken time", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		room := testCalendar{ws: ws, id: types.NewIDV7Random(), name: new("Room A"), noOverlap: true,
			membersCanEdit: true}
		taken := calendars.Event{Workspace: ws, ID: types.NewIDV7Random(), Calendar: room.id, Title: "Weekly",
			Start: start.AddDate(0, 0, -7).Add(30 * time.Minute), End: start.AddDate(0, 0, -7).Add(90 * time.Minute),
			Busy: true, Recurrence: "FREQ=WEEKLY"}
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectCalendarForUpdate").WithArgs(ws, room.id).WillReturnRows(room.rows(m.write))
		m.write.ExpectQuery("-- name: CountCalendarEvents").WithArgs(ws, room.id).
			WillReturnRows(m.write.NewRows([]string{"count"}).AddRow(int64(1)))
		m.write.ExpectQuery("-- name: SelectCalendarEventsInRange").WithArgs(anyArgs(5)...).
			WillReturnRows(eventRows(m.write, taken))
		m.write.ExpectQuery("-- name: SelectCalendarEventOverrides").WithArgs(anyArgs(5)...).
			WillReturnRows(eventRows(m.write))
		m.write.ExpectRollback()

		_, err := i.CreateEvent(t.Context(), ws, room.id, calendars.EventParams{
			Title: "Review", Start: start, End: start.Add(time.Hour),
		}, calendars.Actor{User: me})
		require.ErrorIs(t, err, calendars.ErrOverlap)
	})

	t.Run("bad events", func(t *testing.T) {
		i, m := getInstance(t)
		for _, p := range []calendars.EventParams{
			{Title: "", Start: start, End: start},
			{Title: "Backwards", Start: start, End: start.Add(-time.Hour)},
			{Title: "Nowhere", Start: start, End: start, TimeZone: "Mars/Olympus"},
			{Title: "All day at 9", Start: start, End: start.Add(24 * time.Hour), AllDay: true},
		} {
			enabled(m, ws, true)
			_, err := i.CreateEvent(t.Context(), ws, types.NewIDV7Random(), p, calendars.Actor{User: me})
			require.ErrorIs(t, err, calendars.ErrInvalidEvent, p.Title)
		}
		enabled(m, ws, true)
		_, err := i.CreateEvent(t.Context(), ws, types.NewIDV7Random(), calendars.EventParams{
			Title: "Too often", Start: start, End: start, Recurrence: "FREQ=MINUTELY",
		}, calendars.Actor{User: me})
		require.ErrorIs(t, err, calendars.ErrInvalidRecurrence)
	})
}

func TestInstance_ChangeOccurrences(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	c := testCalendar{ws: ws, id: types.NewIDV7Random(), owner: &me, name: new("Work")}
	series := calendars.Event{Workspace: ws, ID: types.NewIDV7Random(), Calendar: c.id, Title: "Daily",
		Start: start, End: start.Add(15 * time.Minute), Busy: true, Recurrence: "FREQ=DAILY"}
	third := start.AddDate(0, 0, 2)

	expectTarget := func(m *mocks) {
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectCalendarEvent :one").WithArgs(ws, series.ID).
			WillReturnRows(eventRows(m.write, series))
		m.write.ExpectQuery("-- name: SelectCalendarForUpdate").WithArgs(ws, c.id).WillReturnRows(c.rows(m.write))
		m.write.ExpectQuery("-- name: SelectCalendarEventForUpdate").WithArgs(ws, series.ID).
			WillReturnRows(eventRows(m.write, series))
	}

	t.Run("one occurrence changed becomes an event of its own", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		expectTarget(m)
		m.write.ExpectQuery("-- name: SelectCalendarEventOverride").WithArgs(ws, series.ID, third).
			WillReturnError(errNoRows)
		moved := series
		moved.ID, moved.Parent, moved.RecurrenceID, moved.Recurrence = types.NewIDV7Random(), new(series.ID),
			new(third), ""
		moved.Start, moved.End = third.Add(2*time.Hour), third.Add(2*time.Hour+15*time.Minute)
		m.write.ExpectQuery("-- name: InsertCalendarEvent").WithArgs(anyArgs(23)...).
			WillReturnRows(eventRows(m.write, moved))
		expectAttendees(m.write, ws, series.ID, nil)
		m.write.ExpectExec("-- name: ResetOccurrenceAnswers").WithArgs(third, ws, series.ID).
			WillReturnResult(pgxmock.NewResult("INSERT", 0))
		expectExternal(m.write, ws, series.ID)
		expectLive(m, calendars.EventEventUpdated)
		m.write.ExpectCommit()

		updated := testhelpers.WatchMetric(t, "bp_calendars_events_updated_total", "scope", "one")
		got, err := i.UpdateEvent(t.Context(), ws, series.ID, calendars.ScopeOne, new(third),
			calendars.UpdateEventParams{Start: new(moved.Start), End: new(moved.End)}, calendars.Actor{User: me})
		require.NoError(t, err)
		updated(1)
		assert.Equal(t, series.ID, *got.Parent)
		assert.Equal(t, third, got.RecurrenceID.UTC())
	})

	t.Run("one occurrence deleted is skipped by its series", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		expectTarget(m)
		m.write.ExpectQuery("-- name: SelectCalendarEventOverride").WithArgs(ws, series.ID, third).
			WillReturnError(errNoRows)
		expectAttendees(m.write, ws, series.ID, nil)
		expectExternal(m.write, ws, series.ID)
		skipped := series
		skipped.ExDates = []time.Time{third}
		m.write.ExpectQuery("-- name: UpdateCalendarEvent").
			WithArgs(append(anyArgs(9), timesWith(third), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
				pgxmock.AnyArg(), types.NullIDV7{}, pgtype.Text{}, pgxmock.AnyArg(), pgxmock.AnyArg())...).
			WillReturnRows(eventRows(m.write, skipped))
		expectLive(m, calendars.EventEventDeleted)
		m.write.ExpectCommit()

		deleted := testhelpers.WatchMetric(t, "bp_calendars_events_deleted_total", "scope", "one")
		require.NoError(t, i.DeleteEvent(t.Context(), ws, series.ID, calendars.ScopeOne, new(third),
			calendars.Actor{User: me}))
		deleted(1)
	})

	t.Run("a time the series has no occurrence at", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		expectTarget(m)
		odd := third.Add(time.Hour)
		m.write.ExpectQuery("-- name: SelectCalendarEventOverride").WithArgs(ws, series.ID, odd).
			WillReturnError(errNoRows)
		m.write.ExpectRollback()
		require.ErrorIs(t, i.DeleteEvent(t.Context(), ws, series.ID, calendars.ScopeOne, new(odd),
			calendars.Actor{User: me}), calendars.ErrInvalidOccurrence)
	})
}

func TestInstance_EventOutsideWorkHours(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	start := time.Date(2026, 12, 5, 22, 0, 0, 0, time.UTC)
	i, m := getInstance(t)
	m.workHours.ExpectedCalls = nil
	m.workHours.On("CheckEvent", mock.Anything, ws, me, start, start.Add(time.Hour), false).
		Return(workhours.ErrOutsideWorkHours).Once()
	enabled(m, ws, true)
	_, err := i.CreateEvent(t.Context(), ws, types.NewIDV7Random(), calendars.EventParams{
		Title: "Late", Start: start, End: start.Add(time.Hour),
	}, calendars.Actor{User: me})
	require.ErrorIs(t, err, workhours.ErrOutsideWorkHours)
}

// sameInstant matches a time by its instant, whatever its offset.
type sameInstant time.Time

func (s sameInstant) Match(v any) bool {
	at, ok := v.(time.Time)
	return ok && at.Equal(time.Time(s))
}

func TestInstance_ChangeOccurrences_Offset(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	paris, errZone := time.LoadLocation("Europe/Paris")
	require.NoError(t, errZone)
	// Mondays at 9:30 in Paris, across the end of daylight saving time.
	start := time.Date(2026, 10, 19, 9, 30, 0, 0, paris)
	c := testCalendar{ws: ws, id: types.NewIDV7Random(), owner: &me, name: new("Work")}
	series := calendars.Event{Workspace: ws, ID: types.NewIDV7Random(), Calendar: c.id, Title: "Weekly",
		Start: start.UTC(), End: start.Add(time.Hour).UTC(), TimeZone: "Europe/Paris", Busy: true,
		Recurrence: "FREQ=WEEKLY"}
	listed, errList := calendars.Occurrences(
		[]calendars.Event{series},
		start.AddDate(0, 0, 1),
		start.AddDate(0, 0, 8),
		10,
	)
	require.NoError(t, errList)
	require.Len(t, listed, 1)
	second := *listed[0].RecurrenceID

	expectTarget := func(m *mocks) {
		enabled(m, ws, true)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectCalendarEvent :one").WithArgs(ws, series.ID).
			WillReturnRows(eventRows(m.write, series))
		m.write.ExpectQuery("-- name: SelectCalendarForUpdate").WithArgs(ws, c.id).WillReturnRows(c.rows(m.write))
		m.write.ExpectQuery("-- name: SelectCalendarEventForUpdate").WithArgs(ws, series.ID).
			WillReturnRows(eventRows(m.write, series))
		m.write.ExpectQuery("-- name: SelectCalendarEventOverride").WithArgs(ws, series.ID, sameInstant(second)).
			WillReturnError(errNoRows)
	}

	for name, given := range map[string]time.Time{
		"in UTC, as listed": second,
		"with an offset":    second.In(time.FixedZone("", 3600)),
	} {
		t.Run("one occurrence named "+name, func(t *testing.T) {
			i, m := getInstance(t)
			expectTarget(m)
			moved := series
			moved.ID, moved.Parent, moved.RecurrenceID, moved.Recurrence = types.NewIDV7Random(), &series.ID,
				&second, ""
			moved.Start, moved.End = second.Add(2*time.Hour), second.Add(3*time.Hour)
			m.write.ExpectQuery("-- name: InsertCalendarEvent").WithArgs(anyArgs(23)...).
				WillReturnRows(eventRows(m.write, moved))
			expectAttendees(m.write, ws, series.ID, nil)
			m.write.ExpectExec("-- name: ResetOccurrenceAnswers").WithArgs(sameInstant(second), ws, series.ID).
				WillReturnResult(pgxmock.NewResult("INSERT", 0))
			expectExternal(m.write, ws, series.ID)
			expectLive(m, calendars.EventEventUpdated)
			m.write.ExpectCommit()

			got, err := i.UpdateEvent(t.Context(), ws, series.ID, calendars.ScopeOne, &given,
				calendars.UpdateEventParams{Start: &moved.Start, End: &moved.End}, calendars.Actor{User: me})
			require.NoError(t, err)
			assert.True(t, got.RecurrenceID.Equal(second))
		})

		t.Run("it and the following ones named "+name, func(t *testing.T) {
			i, m := getInstance(t)
			expectTarget(m)
			expectAttendees(m.write, ws, series.ID, nil)
			expectExternal(m.write, ws, series.ID)
			m.write.ExpectExec("-- name: DeleteCalendarEventOverridesFrom").
				WithArgs(ws, series.ID, sameInstant(second)).WillReturnResult(pgxmock.NewResult("DELETE", 0))
			m.write.ExpectQuery("-- name: UpdateCalendarEvent").WithArgs(anyArgs(18)...).
				WillReturnRows(eventRows(m.write, series))
			expectLive(m, calendars.EventEventDeleted)
			m.write.ExpectCommit()

			require.NoError(t, i.DeleteEvent(t.Context(), ws, series.ID, calendars.ScopeFollowing, &given,
				calendars.Actor{User: me}))
		})
	}
}
