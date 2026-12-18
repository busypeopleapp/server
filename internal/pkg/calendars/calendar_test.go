package calendars_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_Calendars(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("not without calendars", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, false)
		_, err := i.Calendars(t.Context(), ws, calendars.Actor{User: me})
		require.ErrorIs(t, err, calendars.ErrDisabled)
	})

	t.Run("the default one is made, others' private ones show busy slots, unnamed", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		mine := testCalendar{ws: ws, id: types.NewIDV7Random(), owner: &me, isDefault: true, private: true}
		theirs := testCalendar{ws: ws, id: types.NewIDV7Random(), owner: &other, name: new("Job interviews"),
			private: true}
		room := testCalendar{ws: ws, id: types.NewIDV7Random(), name: new("Room A"), membersCanEdit: true}
		m.write.ExpectExec("-- name: EnsureDefaultCalendar").WithArgs(ws, me).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		rows := m.write.NewRows(append(calendarColumns, "pref_hidden", "pref_color", "subscribed"))
		for _, c := range []testCalendar{mine, room, theirs} {
			rows.AddRow(append(c.values(), c.owner != nil && *c.owner == other, pgtypeText(nil), c.owner == nil ||
				*c.owner != me)...)
		}
		m.write.ExpectQuery("-- name: SelectUserCalendars").WithArgs(me, ws, false).WillReturnRows(rows)

		list, err := i.Calendars(t.Context(), ws, calendars.Actor{User: me})
		require.NoError(t, err)
		require.Len(t, list, 3)
		assert.True(t, list[0].Default)
		assert.Empty(t, list[0].Name)
		assert.True(t, list[0].CanManage)
		assert.Equal(t, calendars.AccessFull, list[0].Access)

		assert.True(t, list[0].Subscribed, "one's own calendars are always subscribed")
		assert.Equal(t, "Room A", list[1].Name)
		assert.True(t, list[1].Subscribed)
		assert.True(t, list[1].CanEdit, "members may edit this shared calendar")
		assert.False(t, list[1].CanManage)

		assert.Equal(t, calendars.AccessBusy, list[2].Access)
		assert.Empty(t, list[2].Name, "a private calendar's name is not shown")
		assert.True(t, list[2].Hidden)
	})
}

func TestInstance_CreateCalendar(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("only workspace admins share calendars", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		_, err := i.CreateCalendar(t.Context(), ws, calendars.CalendarParams{Name: "Room", Shared: true},
			calendars.Actor{User: me})
		require.ErrorIs(t, err, calendars.ErrForbidden)
	})

	t.Run("bad names and colors, shared options on a personal one", func(t *testing.T) {
		i, m := getInstance(t)
		for _, p := range []calendars.CalendarParams{
			{Name: " "}, {Name: "Work", Color: "red"}, {Name: "Work", NoOverlap: true},
		} {
			enabled(m, ws, true)
			_, err := i.CreateCalendar(t.Context(), ws, p, calendars.Actor{User: me})
			require.ErrorIs(t, err, calendars.ErrInvalidCalendar)
		}
	})

	t.Run("at most 10 personal calendars", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: LockCalendarOwner").WithArgs(me).WillReturnResult(pgxmock.NewResult("SELECT", 1))
		m.write.ExpectQuery("-- name: CountOwnerCalendars").WithArgs(ws, me).
			WillReturnRows(m.write.NewRows([]string{"count"}).AddRow(int64(calendars.MaxCalendars)))
		m.write.ExpectRollback()
		_, err := i.CreateCalendar(t.Context(), ws, calendars.CalendarParams{Name: "Work"}, calendars.Actor{User: me})
		require.ErrorIs(t, err, calendars.ErrTooManyCalendars)
	})

	t.Run("a shared calendar is public by default, and announced", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		room := testCalendar{ws: ws, id: types.NewIDV7Random(), name: new("Room A"), noOverlap: true}
		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: LockCalendarOwner").WithArgs(ws).WillReturnResult(pgxmock.NewResult("SELECT", 1))
		m.write.ExpectQuery("-- name: CountSharedCalendars").WithArgs(ws).
			WillReturnRows(m.write.NewRows([]string{"count"}).AddRow(int64(3)))
		m.write.ExpectQuery("-- name: InsertCalendar").WithArgs(anyArgs(9)...).WillReturnRows(room.rows(m.write))
		m.write.ExpectQuery("-- name: SubscribeCalendar").WithArgs(ws, room.id, me).
			WillReturnRows(m.write.NewRows([]string{"hidden", "color"}).AddRow(false, pgtypeText(nil)))
		expectLive(m, calendars.EventCalendarCreated)
		m.write.ExpectCommit()
		c, err := i.CreateCalendar(t.Context(), ws, calendars.CalendarParams{Name: "Room A", Shared: true,
			NoOverlap: true}, calendars.Actor{User: me, WorkspaceAdmin: true})
		require.NoError(t, err)
		assert.True(t, c.Subscribed, "its creator is subscribed")
		assert.True(t, c.CanManage)
		assert.True(t, c.NoOverlap)
	})
}

func TestInstance_UpdateCalendar(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("an empty name clears a default calendar's", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		c := testCalendar{ws: ws, id: types.NewIDV7Random(), owner: &me, name: new("Mine"), isDefault: true}
		cleared := c
		cleared.name = nil
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectCalendarForUpdate").WithArgs(ws, c.id).WillReturnRows(c.rows(m.write))
		m.write.ExpectQuery("-- name: UpdateCalendar").
			WithArgs(true, pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
				pgxmock.AnyArg(), ws, c.id).
			WillReturnRows(cleared.rows(m.write))
		expectLive(m, calendars.EventCalendarUpdated)
		m.write.ExpectCommit()
		got, err := i.UpdateCalendar(t.Context(), ws, c.id, calendars.UpdateCalendarParams{Name: new("")},
			calendars.Actor{User: me})
		require.NoError(t, err)
		assert.Empty(t, got.Name)
	})

	t.Run("but not another calendar's", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		c := testCalendar{ws: ws, id: types.NewIDV7Random(), owner: &me, name: new("Work")}
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectCalendarForUpdate").WithArgs(ws, c.id).WillReturnRows(c.rows(m.write))
		m.write.ExpectRollback()
		_, err := i.UpdateCalendar(t.Context(), ws, c.id, calendars.UpdateCalendarParams{Name: new(" ")},
			calendars.Actor{User: me})
		require.ErrorIs(t, err, calendars.ErrInvalidCalendar)
	})
}

func TestInstance_DeleteCalendar(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a default calendar stays", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		c := testCalendar{ws: ws, id: types.NewIDV7Random(), owner: &me, isDefault: true}
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectCalendarForUpdate").WithArgs(ws, c.id).WillReturnRows(c.rows(m.write))
		m.write.ExpectRollback()
		require.ErrorIs(t, i.DeleteCalendar(t.Context(), ws, c.id, calendars.Actor{User: me}),
			calendars.ErrDefaultCalendar)
	})

	t.Run("only its owner deletes a personal calendar, even a workspace admin cannot", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		c := testCalendar{ws: ws, id: types.NewIDV7Random(), owner: &other, name: new("Work")}
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectCalendarForUpdate").WithArgs(ws, c.id).WillReturnRows(c.rows(m.write))
		m.write.ExpectRollback()
		require.ErrorIs(t, i.DeleteCalendar(t.Context(), ws, c.id, calendars.Actor{User: me, WorkspaceAdmin: true}),
			calendars.ErrForbidden)
	})
}

func anyArgs(n int) []any {
	args := make([]any, n)
	for k := range args {
		args[k] = pgxmock.AnyArg()
	}
	return args
}
