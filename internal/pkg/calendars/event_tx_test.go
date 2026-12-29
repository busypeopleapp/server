package calendars_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_EventInTx(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	cal := types.NewIDV7Random()
	e := calendars.Event{Workspace: ws, ID: types.NewIDV7Random(), Calendar: cal, Title: "Review",
		Start: start, End: start.Add(time.Hour), Busy: true, CreatedBy: &me}
	owner := testCalendar{ws: ws, id: cal, owner: &me, name: new("Work")}

	// Read in the transaction given, on the primary: never on the replica.
	i, m := getInstance(t)
	m.write.ExpectBegin()
	tx, err := m.write.Begin(t.Context())
	require.NoError(t, err)
	enabled(m, ws, true)
	m.write.ExpectQuery("-- name: SelectCalendarEvent :one").WithArgs(ws, e.ID).
		WillReturnRows(eventRows(m.write, e))
	m.write.ExpectQuery("-- name: SelectCalendar :one").WithArgs(ws, cal).WillReturnRows(owner.rows(m.write))
	m.write.ExpectQuery("-- name: SelectEventAttendees").WithArgs(ws, []types.IDV7{e.ID}).
		WillReturnRows(m.write.NewRows(attendeeColumns))
	expectExternal(m.write, ws, e.ID)

	got, err := i.EventInTx(t.Context(), tx, ws, e.ID, calendars.Actor{User: me})
	require.NoError(t, err)
	assert.Equal(t, "Review", got.Title)
}

func TestInstance_LocateForBot(t *testing.T) {
	ws, bot, person := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

	t.Run("an event of its own calendar", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)
		cal := types.NewIDV7Random()
		e := calendars.Event{Workspace: ws, ID: types.NewIDV7Random(), Calendar: cal, Title: "Review",
			Start: start, End: start.Add(time.Hour), Busy: true, CreatedBy: &bot}
		enabled(m, ws, true)
		m.write.ExpectQuery("-- name: SelectCalendarEvent :one").WithArgs(ws, e.ID).
			WillReturnRows(eventRows(m.write, e))
		m.write.ExpectQuery("-- name: SelectCalendar :one").WithArgs(ws, cal).
			WillReturnRows(testCalendar{ws: ws, id: cal, owner: &bot, name: new("Work")}.rows(m.write))
		m.write.ExpectQuery("-- name: SelectEventAttendees").WithArgs(ws, []types.IDV7{e.ID}).
			WillReturnRows(m.write.NewRows(attendeeColumns))
		expectExternal(m.write, ws, e.ID)
		got, sees, err := i.LocateForBot(t.Context(), tx, ws, bot, e.ID)
		require.NoError(t, err)
		assert.True(t, sees)
		assert.Equal(t, cal, got)
	})

	t.Run("no such event", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)
		enabled(m, ws, true)
		m.write.ExpectQuery("-- name: SelectCalendarEvent :one").WithArgs(ws, person).WillReturnError(pgx.ErrNoRows)
		_, sees, err := i.LocateForBot(t.Context(), tx, ws, bot, person)
		require.NoError(t, err)
		assert.False(t, sees)
	})

	t.Run("calendars off", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)
		enabled(m, ws, false)
		_, sees, err := i.LocateForBot(t.Context(), tx, ws, bot, person)
		require.NoError(t, err)
		assert.False(t, sees)
	})
}
