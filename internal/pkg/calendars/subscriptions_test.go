package calendars_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_SharedCalendars(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	room := testCalendar{ws: ws, id: types.NewIDV7Random(), name: new("Room A"), description: new("12 seats")}
	board := testCalendar{ws: ws, id: types.NewIDV7Random(), name: new("Board room"), private: true,
		description: new("Confidential")}

	t.Run("every shared calendar, private ones without name nor description, with subscriptions", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		rows := m.read.NewRows(append(calendarColumns, "pref_hidden", "pref_color", "subscribed", "full_count"))
		rows.AddRow(append(board.values(), false, pgtypeText(nil), false, int64(7))...)
		rows.AddRow(append(room.values(), true, pgtypeText(new("#ff0000")), true, int64(7))...)
		// Wildcards in the search are taken literally.
		m.read.ExpectQuery("-- name: SelectSharedCalendars").
			WithArgs(me, ws, db.FromString(`50\%\_room`), false, int32(0), int32(20)).
			WillReturnRows(rows)
		list, total, err := i.SharedCalendars(t.Context(), ws, " 50%_room ", 0, 20, calendars.Actor{User: me})
		require.NoError(t, err)
		assert.Equal(t, int64(7), total)
		require.Len(t, list, 2)
		assert.Equal(t, calendars.AccessBusy, list[0].Access)
		assert.Empty(t, list[0].Name)
		assert.Empty(t, list[0].Description)
		assert.False(t, list[0].Subscribed)
		assert.Equal(t, "12 seats", list[1].Description)
		assert.True(t, list[1].Subscribed)
		assert.True(t, list[1].Hidden)
		assert.Equal(t, "#ff0000", list[1].PrefColor)
	})
}

func TestInstance_Subscribe(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a shared calendar, keeping one's prefs", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		room := testCalendar{ws: ws, id: types.NewIDV7Random(), name: new("Room A")}
		m.write.ExpectQuery("-- name: SelectCalendar").WithArgs(ws, room.id).WillReturnRows(room.rows(m.write))
		m.write.ExpectQuery("-- name: SubscribeCalendar").WithArgs(ws, room.id, me).
			WillReturnRows(m.write.NewRows([]string{"hidden", "color"}).AddRow(true, pgtypeText(new("#00ff00"))))
		c, err := i.Subscribe(t.Context(), ws, room.id, calendars.Actor{User: me})
		require.NoError(t, err)
		assert.True(t, c.Subscribed)
		assert.True(t, c.Hidden)
		assert.Equal(t, "#00ff00", c.PrefColor)
	})

	t.Run("one's own calendar is always listed", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		mine := testCalendar{ws: ws, id: types.NewIDV7Random(), owner: &me, name: new("Work")}
		m.write.ExpectQuery("-- name: SelectCalendar").WithArgs(ws, mine.id).WillReturnRows(mine.rows(m.write))
		c, err := i.Subscribe(t.Context(), ws, mine.id, calendars.Actor{User: me})
		require.NoError(t, err)
		assert.True(t, c.Subscribed)
	})

	t.Run("workspace admins list the shared calendars they manage", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		m.write.ExpectExec("-- name: EnsureDefaultCalendar").WithArgs(ws, me).
			WillReturnResult(pgxmock.NewResult("INSERT", 0))
		room := testCalendar{ws: ws, id: types.NewIDV7Random(), name: new("Room A")}
		m.write.ExpectQuery("-- name: SelectUserCalendars").WithArgs(me, ws, true).
			WillReturnRows(m.write.NewRows(append(calendarColumns, "pref_hidden", "pref_color", "subscribed")).
				AddRow(append(room.values(), false, pgtypeText(nil), false)...))
		list, err := i.Calendars(t.Context(), ws, calendars.Actor{User: me, WorkspaceAdmin: true})
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.False(t, list[0].Subscribed)
		assert.True(t, list[0].CanManage)
	})
}
