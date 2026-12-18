package calendars_test

import (
	"crypto/sha256"
	"strings"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
	usersMocks "busypeople.tech/server/testhelpers/mocks/internals/users"
)

var appPasswordColumns = []string{"workspace", "id", "user", "name", "token_hash", "created_at", "last_used_at"}

func TestInstance_DavSignIn(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	sum := sha256.Sum256([]byte("secret"))
	passwordRow := func(m *mocks) {
		m.read.ExpectQuery("-- name: SelectAppPasswordByToken").WithArgs(sum[:]).
			WillReturnRows(m.read.NewRows(appPasswordColumns).
				AddRow(ws, types.NewIDV7Random(), me, "iPhone", sum[:], time.Now(), pgtypeTime(nil)))
	}
	user := func(t *testing.T, active bool) *usersMocks.User {
		t.Helper()
		u := usersMocks.NewUser(t)
		u.On("Active").Return(active).Maybe()
		u.On("Email").Return("Me@Example.com").Maybe()
		u.On("Locale").Return(i18n.DefaultLocale).Maybe()
		return u
	}

	t.Run("an unknown password does not sign in", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectAppPasswordByToken").WithArgs(pgxmock.AnyArg()).WillReturnError(errNoRows)
		_, err := i.DavSignIn(t.Context(), "me@example.com", "nope")
		require.ErrorIs(t, err, calendars.ErrDavUnauthorized)
	})

	t.Run("the password goes with its member's email only", func(t *testing.T) {
		i, m := getInstance(t)
		passwordRow(m)
		served(t, m, ws, repository.WorkspaceStateActive)
		m.workspaces.On("IsMember", mock.Anything, ws, me).Return(true, nil).Once()
		m.users.On("Get", mock.Anything, me).Return(user(t, true), nil).Once()
		_, err := i.DavSignIn(t.Context(), "someone@example.com", "secret")
		require.ErrorIs(t, err, calendars.ErrDavUnauthorized)
	})

	t.Run("members who left, workspaces without calendars and locked ones do not sign in", func(t *testing.T) {
		i, m := getInstance(t)
		passwordRow(m)
		served(t, m, ws, repository.WorkspaceStateActive)
		m.workspaces.On("IsMember", mock.Anything, ws, me).Return(false, nil).Once()
		_, err := i.DavSignIn(t.Context(), "me@example.com", "secret")
		require.ErrorIs(t, err, calendars.ErrDavUnauthorized)

		passwordRow(m)
		enabled(m, ws, false)
		_, err = i.DavSignIn(t.Context(), "me@example.com", "secret")
		require.ErrorIs(t, err, calendars.ErrDavUnauthorized)

		passwordRow(m)
		served(t, m, ws, repository.WorkspaceStateLocked)
		_, err = i.DavSignIn(t.Context(), "me@example.com", "secret")
		require.ErrorIs(t, err, calendars.ErrDavUnauthorized, "a locked workspace serves no calendar")
	})

	t.Run("workspaces without calendar sync, by plan or by admins, do not sign in", func(t *testing.T) {
		i, m := getInstance(t)
		for _, s := range []sync{syncOffByPlan, syncOffByAdmin} {
			passwordRow(m)
			synced(m, ws, s)
			_, err := i.DavSignIn(t.Context(), "me@example.com", "secret")
			require.ErrorIs(t, err, calendars.ErrDavUnauthorized)
		}
	})

	t.Run("an app password and the email, in any case, sign in", func(t *testing.T) {
		i, m := getInstance(t)
		passwordRow(m)
		served(t, m, ws, repository.WorkspaceStateActive)
		m.workspaces.On("IsMember", mock.Anything, ws, me).Return(true, nil).Once()
		m.workspaces.On("IsAdmin", mock.Anything, ws, me).Return(true, nil).Once()
		m.users.On("Get", mock.Anything, me).Return(user(t, true), nil).Once()
		m.write.ExpectExec("-- name: TouchAppPassword").WithArgs(ws, pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		acc, err := i.DavSignIn(t.Context(), " me@example.com", "secret")
		require.NoError(t, err)
		assert.Equal(t, me, acc.User)
		assert.Equal(t, ws, acc.Workspace)
		assert.True(t, acc.WorkspaceAdmin)
	})
}

func TestInstance_DavCollections(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)
	enabled(m, ws, true)
	mine := testCalendar{ws: ws, id: types.NewIDV7Random(), owner: &me, isDefault: true, private: true}
	theirs := testCalendar{ws: ws, id: types.NewIDV7Random(), owner: &other, name: new("Theirs")}
	room := testCalendar{ws: ws, id: types.NewIDV7Random(), name: new("Room A")}
	secretRoom := testCalendar{ws: ws, id: types.NewIDV7Random(), name: new("Board room"), private: true}
	m.write.ExpectExec("-- name: EnsureDefaultCalendar").WithArgs(ws, me).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
	rows := m.write.NewRows(append(calendarColumns, "pref_hidden", "pref_color", "subscribed"))
	for _, c := range []testCalendar{mine, room, secretRoom, theirs} {
		rows.AddRow(append(c.values(), false, pgtypeText(nil), true)...)
	}
	m.write.ExpectQuery("-- name: SelectUserCalendars").WithArgs(me, ws, false).WillReturnRows(rows)
	project := projectsMocks.NewProject(t)
	pid := types.NewIDV7Random()
	project.On("ID").Return(pid)
	project.On("Name").Return("Apollo")
	m.projects.On("GetUserProjectsInWorkspace", mock.Anything, me, ws).Return([]projects.Project{project}, nil).Once()

	list, err := i.DavCollections(
		t.Context(),
		calendars.DavAccount{Workspace: ws, User: me, Locale: i18n.DefaultLocale},
	)
	require.NoError(t, err)
	assert.Equal(t, []calendars.DavCollection{
		{Name: mine.id.String(), DisplayName: "Default"},
		{Name: room.id.String(), DisplayName: "Room A"},
		{Name: calendars.DavProjectPrefix + pid.String(), DisplayName: "Apollo"},
	}, list, "not others' personal calendars, nor shared ones read as busy slots")
}

func TestInstance_DavSnapshot(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	acc := calendars.DavAccount{Workspace: ws, User: me, Locale: i18n.DefaultLocale}
	c := testCalendar{ws: ws, id: types.NewIDV7Random(), owner: &me, name: new("Work")}
	start := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	series := calendars.Event{Workspace: ws, ID: types.NewIDV7Random(), Calendar: c.id, UID: "weekly@test",
		Title: "Weekly", Start: start, End: start.Add(time.Hour), Busy: true, Recurrence: "FREQ=WEEKLY"}
	moved := series
	moved.ID, moved.Parent, moved.RecurrenceID = types.NewIDV7Random(), &series.ID, new(start.AddDate(0, 0, 7))
	moved.Start, moved.End, moved.Recurrence = start.AddDate(0, 0, 8), start.AddDate(0, 0, 8).Add(time.Hour), ""
	single := calendars.Event{Workspace: ws, ID: types.NewIDV7Random(), Calendar: c.id, Title: "Lunch",
		Start: start, End: start.Add(time.Hour), Busy: true}

	// snapshot reads the calendar with `events`.
	snapshot := func(t *testing.T, i *calendars.Instance, m *mocks, events ...calendars.Event) calendars.DavSnapshot {
		t.Helper()
		enabled(m, ws, true)
		m.read.ExpectQuery("-- name: SelectCalendar").WithArgs(ws, c.id).WillReturnRows(c.rows(m.read))
		var main, overrides []calendars.Event
		for _, e := range events {
			if e.Parent != nil {
				overrides = append(overrides, e)
			} else {
				main = append(main, e)
			}
		}
		m.read.ExpectQuery("-- name: SelectCalendarEventsInRange").WithArgs(anyArgs(5)...).
			WillReturnRows(eventRows(m.read, main...))
		m.read.ExpectQuery("-- name: SelectCalendarEventOverrides").WithArgs(anyArgs(5)...).
			WillReturnRows(eventRows(m.read, overrides...))
		m.read.ExpectQuery("-- name: SelectEventAttendees").WithArgs(ws, pgxmock.AnyArg()).
			WillReturnRows(m.read.NewRows(attendeeColumns))
		m.write.ExpectExec("-- name: UpsertSyncState").WithArgs(append([]any{ws, me, c.id.String()}, anyArgs(3)...)...).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		s, err := i.DavSnapshot(t.Context(), acc, c.id.String())
		require.NoError(t, err)
		return s
	}

	t.Run("one object per UID, a series with its changed occurrences", func(t *testing.T) {
		i, m := getInstance(t)
		s := snapshot(t, i, m, series, single, moved)
		require.Len(t, s.Objects, 2)
		assert.Equal(t, "weekly@test.ics", s.Objects[0].Name)
		assert.Equal(t, 2, strings.Count(string(s.Objects[0].Data), "BEGIN:VEVENT"))
		assert.NotContains(t, string(s.Objects[0].Data), "METHOD:")
		assert.Equal(t, "Work", s.Collection.DisplayName)
		assert.Equal(t, "urn:busypeople:sync:"+s.CTag, s.Token)

		again := snapshot(t, i, m, series, single, moved)
		assert.Equal(t, s.Token, again.Token, "the same content, the same token")
	})

	t.Run("changes since a token: changed, added and gone objects", func(t *testing.T) {
		i, m := getInstance(t)
		before := snapshot(t, i, m, series, single)
		renamed := series
		renamed.Title = "Weekly sync"
		added := calendars.Event{Workspace: ws, ID: types.NewIDV7Random(), Calendar: c.id, Title: "New",
			Start: start, End: start.Add(time.Hour), Busy: true}
		after := snapshot(t, i, m, renamed, added)
		assert.NotEqual(t, before.Token, after.Token)

		names, etags := make([]string, 0, 2), make([]string, 0, 2)
		for _, o := range before.Objects {
			names, etags = append(names, o.Name), append(etags, o.ETag)
		}
		m.read.ExpectQuery("-- name: SelectSyncState").WithArgs(ws, me, c.id.String(), before.Token).
			WillReturnRows(m.read.NewRows([]string{"names", "etags"}).AddRow(names, etags))
		updated, deleted, err := i.DavChanges(t.Context(), acc, after, before.Token)
		require.NoError(t, err)
		require.Len(t, updated, 2)
		assert.Equal(t, []string{single.ID.String() + ".ics"}, deleted)

		m.read.ExpectQuery("-- name: SelectSyncState").WithArgs(ws, me, c.id.String(), "urn:old").
			WillReturnError(errNoRows)
		_, _, err = i.DavChanges(t.Context(), acc, after, "urn:old")
		require.ErrorIs(t, err, calendars.ErrInvalidSyncToken)
	})

	t.Run("collections the account cannot read, or that do not exist", func(t *testing.T) {
		i, m := getInstance(t)
		_, err := i.DavSnapshot(t.Context(), acc, "nope")
		require.ErrorIs(t, err, calendars.ErrNoSuchCalendar)

		other := types.NewIDV7Random()
		theirs := testCalendar{ws: ws, id: types.NewIDV7Random(), owner: &other, name: new("Theirs")}
		enabled(m, ws, true)
		m.read.ExpectQuery("-- name: SelectCalendar").WithArgs(ws, theirs.id).WillReturnRows(theirs.rows(m.read))
		_, err = i.DavSnapshot(t.Context(), acc, theirs.id.String())
		require.ErrorIs(t, err, calendars.ErrNoSuchCalendar)
	})
}

func TestInstance_AppPasswords(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	actor := calendars.Actor{User: me}

	t.Run("a named password, shown once, kept hashed", func(t *testing.T) {
		i, m := getInstance(t)
		synced(m, ws, syncOn)
		m.write.ExpectQuery("-- name: CountAppPasswords").WithArgs(ws, me).
			WillReturnRows(m.write.NewRows([]string{"count"}).AddRow(int64(2)))
		m.write.ExpectQuery("-- name: InsertAppPassword").WithArgs(ws, me, "iPhone", pgxmock.AnyArg()).
			WillReturnRows(m.write.NewRows(appPasswordColumns).
				AddRow(ws, types.NewIDV7Random(), me, "iPhone", []byte{1}, time.Now(), pgtypeTime(nil)))
		p, password, err := i.CreateAppPassword(t.Context(), ws, "  iPhone ", actor)
		require.NoError(t, err)
		assert.Equal(t, "iPhone", p.Name)
		assert.Len(t, password, 43)
	})

	t.Run("no name, too long a name, too many", func(t *testing.T) {
		i, m := getInstance(t)
		for _, name := range []string{" ", strings.Repeat("x", 101)} {
			synced(m, ws, syncOn)
			_, _, err := i.CreateAppPassword(t.Context(), ws, name, actor)
			require.ErrorIs(t, err, calendars.ErrInvalidAppPassword)
		}
		synced(m, ws, syncOn)
		m.write.ExpectQuery("-- name: CountAppPasswords").WithArgs(ws, me).
			WillReturnRows(m.write.NewRows([]string{"count"}).AddRow(int64(calendars.MaxAppPasswords)))
		_, _, err := i.CreateAppPassword(t.Context(), ws, "Mac", actor)
		require.ErrorIs(t, err, calendars.ErrTooManyAppPasswords)
	})

	t.Run("none is made without calendar sync, by plan or by admins", func(t *testing.T) {
		i, m := getInstance(t)
		synced(m, ws, syncOffByPlan)
		_, _, err := i.CreateAppPassword(t.Context(), ws, "iPhone", actor)
		require.ErrorIs(t, err, calendars.ErrNotInPlan)

		synced(m, ws, syncOffByAdmin)
		_, _, err = i.CreateAppPassword(t.Context(), ws, "iPhone", actor)
		require.ErrorIs(t, err, calendars.ErrSyncDisabled)
	})

	t.Run("revoking another's or an unknown password", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		id := types.NewIDV7Random()
		m.write.ExpectExec("-- name: DeleteAppPassword").WithArgs(ws, me, id).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		require.ErrorIs(t, i.DeleteAppPassword(t.Context(), ws, id, actor), calendars.ErrNoSuchAppPassword)
	})
}
