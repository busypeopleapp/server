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

func Test_Instance_Card(t *testing.T) {
	ws, cal, owner, reader := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random()
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	event := calendars.Event{Workspace: ws, ID: types.NewIDV7Random(), Calendar: cal, Start: start,
		End: start.Add(time.Hour), Busy: true, Title: "Review", Location: "Room 2", CreatedBy: &owner}
	shared := testCalendar{ws: ws, id: cal, name: new("Rooms")}
	private := testCalendar{ws: ws, id: cal, owner: &owner, isDefault: true, private: true}

	expect := func(m *mocks, e calendars.Event, c testCalendar) {
		enabled(m, ws, true)
		m.read.ExpectQuery("-- name: SelectCalendarEvent :one").WithArgs(ws, e.ID).WillReturnRows(eventRows(m.read, e))
		m.read.ExpectQuery("-- name: SelectCalendar :one").WithArgs(ws, cal).WillReturnRows(c.rows(m.read))
		expectAttendees(m.read, ws, e.ID, nil)
	}

	t.Run("the whole event on a public calendar", func(t *testing.T) {
		i, m := getInstance(t)
		expect(m, event, shared)

		card, err := i.Card(t.Context(), ws, event.ID, nil, calendars.Actor{User: reader})
		require.NoError(t, err)
		assert.False(t, card.BusyOnly)
		assert.Equal(t, "Review", card.Event.Title)
		assert.Equal(t, start, card.Start)
	})

	t.Run("busy only on someone's private calendar", func(t *testing.T) {
		i, m := getInstance(t)
		expect(m, event, private)

		card, err := i.Card(t.Context(), ws, event.ID, nil, calendars.Actor{User: reader})
		require.NoError(t, err)
		assert.True(t, card.BusyOnly)
		assert.False(t, card.Hidden)
		assert.Empty(t, card.Event.Title)
		assert.Empty(t, card.Event.Location)
	})

	t.Run("the whole event for an attendee, even on a private calendar", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		m.read.ExpectQuery("-- name: SelectCalendarEvent :one").WithArgs(ws, event.ID).
			WillReturnRows(eventRows(m.read, event))
		m.read.ExpectQuery("-- name: SelectCalendar :one").WithArgs(ws, cal).WillReturnRows(private.rows(m.read))
		expectAttendees(m.read, ws, event.ID, map[types.IDV7]repository.CalendarAnswer{
			reader: repository.CalendarAnswerAccepted,
		})

		card, err := i.Card(t.Context(), ws, event.ID, nil, calendars.Actor{User: reader})
		require.NoError(t, err)
		assert.False(t, card.BusyOnly)
		assert.Equal(t, "Review", card.Event.Title)
	})

	t.Run("a free event is hidden from who sees busy slots only", func(t *testing.T) {
		i, m := getInstance(t)
		free := event
		free.Busy = false
		expect(m, free, private)

		card, err := i.Card(t.Context(), ws, free.ID, nil, calendars.Actor{User: reader})
		require.NoError(t, err)
		assert.True(t, card.Hidden)
	})

	t.Run("an occurrence of a series, and a skipped one", func(t *testing.T) {
		series := event
		series.Recurrence = "FREQ=DAILY;COUNT=5"
		skipped := start.AddDate(0, 0, 3)
		series.ExDates = []time.Time{skipped}
		third := start.AddDate(0, 0, 2)

		i, m := getInstance(t)
		enabled(m, ws, true)
		m.read.ExpectQuery("-- name: SelectCalendarEvent :one").WithArgs(ws, series.ID).
			WillReturnRows(eventRows(m.read, series))
		m.read.ExpectQuery("-- name: SelectCalendarEventOverride").WithArgs(ws, series.ID, third).
			WillReturnError(errNoRows)
		m.read.ExpectQuery("-- name: SelectCalendar :one").WithArgs(ws, cal).WillReturnRows(shared.rows(m.read))
		expectAttendees(m.read, ws, series.ID, nil)
		card, err := i.Card(t.Context(), ws, series.ID, &third, calendars.Actor{User: reader})
		require.NoError(t, err)
		assert.Equal(t, third, card.Start)
		assert.Equal(t, third.Add(time.Hour), card.End)
		assert.False(t, card.Cancelled)

		i, m = getInstance(t)
		enabled(m, ws, true)
		m.read.ExpectQuery("-- name: SelectCalendarEvent :one").WithArgs(ws, series.ID).
			WillReturnRows(eventRows(m.read, series))
		m.read.ExpectQuery("-- name: SelectCalendar :one").WithArgs(ws, cal).WillReturnRows(shared.rows(m.read))
		expectAttendees(m.read, ws, series.ID, nil)
		card, err = i.Card(t.Context(), ws, series.ID, &skipped, calendars.Actor{User: reader})
		require.NoError(t, err)
		assert.True(t, card.Cancelled)
	})

	t.Run("a start the series has no occurrence at", func(t *testing.T) {
		series := event
		series.Recurrence = "FREQ=DAILY;COUNT=5"
		off := start.Add(30 * time.Minute)

		i, m := getInstance(t)
		enabled(m, ws, true)
		m.read.ExpectQuery("-- name: SelectCalendarEvent :one").WithArgs(ws, series.ID).
			WillReturnRows(eventRows(m.read, series))
		m.read.ExpectQuery("-- name: SelectCalendarEventOverride").WithArgs(ws, series.ID, off).
			WillReturnError(errNoRows)
		_, err := i.Card(t.Context(), ws, series.ID, &off, calendars.Actor{User: reader})
		require.ErrorIs(t, err, calendars.ErrInvalidOccurrence)
	})

	t.Run("an unknown event", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		m.read.ExpectQuery("-- name: SelectCalendarEvent :one").WithArgs(ws, event.ID).WillReturnError(errNoRows)

		_, err := i.Card(t.Context(), ws, event.ID, nil, calendars.Actor{User: reader})
		require.ErrorIs(t, err, calendars.ErrNoSuchEvent)
	})
}
