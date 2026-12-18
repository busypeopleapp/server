package calendars_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/pkg/types"
	usersMocks "busypeople.tech/server/testhelpers/mocks/internals/users"
)

func TestInstance_NextFree(t *testing.T) {
	ws, member, caller := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	paris, err := time.LoadLocation("Europe/Paris")
	require.NoError(t, err)
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	require.NoError(t, err)
	cal := types.NewIDV7Random()

	// The Monday after next, at midnight in Paris: within a year of now.
	now := time.Now().In(paris)
	ny, nm, nd := now.Date()
	monday := time.Date(ny, nm, nd+7+(8-int(now.Weekday()))%7, 0, 0, 0, 0, paris)
	at := func(day, hour, minute int) time.Time {
		return time.Date(monday.Year(), monday.Month(), monday.Day()+day, hour, minute, 0, 0, paris)
	}
	busy := func(start, end time.Time) calendars.Event {
		return calendars.Event{Workspace: ws, ID: types.NewIDV7Random(), Calendar: cal, Title: "x",
			Start: start.UTC(), End: end.UTC(), Busy: true, TimeZone: "Europe/Paris"}
	}
	allDay := func(day int) calendars.Event {
		y, m, d := at(day, 0, 0).Date()
		e := busy(time.Date(y, m, d, 0, 0, 0, 0, time.UTC), time.Date(y, m, d+1, 0, 0, 0, 0, time.UTC))
		e.AllDay, e.TimeZone = true, "UTC"
		return e
	}
	week := func(ranges ...workhours.Range) workhours.Schedule {
		var s workhours.Schedule
		for day := time.Monday; day <= time.Friday; day++ {
			s[day] = ranges
		}
		return s
	}
	office := week(workhours.Range{Start: 8 * 60, End: 20 * 60})

	type search struct {
		schedule workhours.Schedule
		memberTZ *string
		minutes  *int
		events   []calendars.Event
		// withCaller searches for another caller than the member, with
		// their time zone and events.
		withCaller   bool
		callerTZ     *string
		callerEvents []calendars.Event
		// invitations of the member, with their answers.
		invitations map[repository.CalendarAnswer]calendars.Event
	}
	// expectBusy expects the reads of a person's busy time.
	expectBusy := func(
		t *testing.T,
		m *mocks,
		user types.IDV7,
		tz *string,
		events []calendars.Event,
		invitations map[repository.CalendarAnswer]calendars.Event,
	) {
		t.Helper()
		u := usersMocks.NewUser(t)
		u.On("TimeZone").Return(tz).Once()
		m.users.On("Get", mock.Anything, user).Return(u, nil).Once()
		m.read.ExpectQuery("-- name: SelectOwnerEventsInRange").WithArgs(anyArgs(5)...).
			WillReturnRows(eventRows(m.read, events...))
		m.read.ExpectQuery("-- name: SelectOwnerEventOverrides").WithArgs(anyArgs(5)...).
			WillReturnRows(eventRows(m.read))
		if len(invitations) == 0 {
			m.read.ExpectQuery("-- name: SelectOwnerCalendars").WithArgs(ws, user).
				WillReturnRows(m.read.NewRows(calendarColumns))
			return
		}
		own := testCalendar{ws: ws, id: types.NewIDV7Random(), owner: &user, isDefault: true}
		m.read.ExpectQuery("-- name: SelectOwnerCalendars").WithArgs(ws, user).WillReturnRows(own.rows(m.read))
		invited := make([]calendars.Event, 0, len(invitations))
		answers := m.read.NewRows(attendeeColumns)
		for answer, e := range invitations {
			invited = append(invited, e)
			answers.AddRow(ws, e.ID, user, pgtypeTime(nil), answer, "", false, pgtypeTime(nil), time.Now())
		}
		m.read.ExpectQuery("-- name: SelectInvitationsInRange").WithArgs(anyArgs(6)...).
			WillReturnRows(eventRows(m.read, invited...))
		m.read.ExpectQuery("-- name: SelectEventOverridesOf").WithArgs(anyArgs(2)...).
			WillReturnRows(eventRows(m.read))
		m.read.ExpectQuery("-- name: SelectEventAttendees").WithArgs(anyArgs(2)...).WillReturnRows(answers)
	}
	// find runs a search from Monday midnight with `s`, by the member
	// themselves unless it is with a caller.
	find := func(t *testing.T, s search) calendars.FreeSlot {
		t.Helper()
		i, m := getInstance(t)
		enabled(m, ws, true)
		if s.minutes == nil {
			m.workspaceSettings.On("Int", mock.Anything, ws, calendars.WorkspaceFreeSlotMinutes).
				Return(int64(30), nil).Once()
		}
		m.workspaces.On("IsMember", mock.Anything, ws, member).Return(true, nil).Once()
		m.workHours.On("Get", mock.Anything, ws).
			Return(workhours.WorkHours{TimeZone: "Europe/Paris", Schedule: s.schedule}, nil).Once()
		expectBusy(t, m, member, s.memberTZ, s.events, s.invitations)
		actor := calendars.Actor{User: member}
		if s.withCaller {
			expectBusy(t, m, caller, s.callerTZ, s.callerEvents, nil)
			actor.User = caller
		}
		got, errFree := i.NextFree(t.Context(), ws, member, s.minutes, new(monday), actor)
		require.NoError(t, errFree)
		return got
	}
	slot := func(t *testing.T, got calendars.FreeSlot, start, end time.Time) {
		t.Helper()
		require.NotNil(t, got.Start)
		assert.Equal(t, start.UTC(), *got.Start)
		assert.Equal(t, end.UTC(), *got.End)
	}

	t.Run("a free day starts with its first working range, the workspace's length", func(t *testing.T) {
		got := find(t, search{schedule: office})
		slot(t, got, at(0, 8, 0), at(0, 8, 30))
		assert.Equal(t, 30, got.Minutes)
		assert.Equal(t, monday.UTC().AddDate(0, 0, calendars.FreeSlotSearchDays), got.SearchedUntil)
	})

	t.Run("after busy events, on the next quarter of an hour", func(t *testing.T) {
		got := find(t, search{schedule: office, minutes: new(60), events: []calendars.Event{
			busy(at(0, 8, 0), at(0, 9, 10)),
			busy(at(0, 9, 50), at(0, 11, 0)), // leaves 9:15–9:50, too short
		}})
		slot(t, got, at(0, 11, 0), at(0, 12, 0))
	})

	t.Run("a slot never crosses a break", func(t *testing.T) {
		got := find(t, search{
			schedule: week(workhours.Range{Start: 8 * 60, End: 12 * 60}, workhours.Range{Start: 14 * 60, End: 18 * 60}),
			events:   []calendars.Event{busy(at(0, 8, 0), at(0, 11, 45))},
		})
		slot(t, got, at(0, 14, 0), at(0, 14, 30))
	})

	t.Run("free events count, cancelled ones do not", func(t *testing.T) {
		free := busy(at(0, 8, 0), at(0, 9, 0))
		free.Busy = false
		cancelled := busy(at(0, 9, 0), at(0, 10, 0))
		cancelled.Status = repository.CalendarEventStatusCancelled
		got := find(t, search{schedule: office, events: []calendars.Event{free, cancelled}})
		slot(t, got, at(0, 9, 0), at(0, 9, 30))
	})

	t.Run("invitations count unless declined, even unanswered", func(t *testing.T) {
		invite := func(start, end time.Time) calendars.Event {
			e := busy(start, end)
			e.Calendar = types.NewIDV7Random()
			return e
		}
		got := find(t, search{schedule: office, invitations: map[repository.CalendarAnswer]calendars.Event{
			repository.CalendarAnswerNeedsAction: invite(at(0, 8, 0), at(0, 9, 0)),
			repository.CalendarAnswerTentative:   invite(at(0, 9, 0), at(0, 10, 0)),
			repository.CalendarAnswerAccepted:    invite(at(0, 10, 0), at(0, 11, 0)),
			repository.CalendarAnswerDeclined:    invite(at(0, 11, 0), at(0, 12, 0)),
		}})
		slot(t, got, at(0, 11, 0), at(0, 11, 30))
	})

	t.Run("an all-day event takes the day in the workspace's time zone", func(t *testing.T) {
		got := find(t, search{schedule: office, events: []calendars.Event{allDay(0)}})
		slot(t, got, at(1, 8, 0), at(1, 8, 30))
	})

	t.Run("in the member's time zone when they have one", func(t *testing.T) {
		// Monday in Tokyo ends at 16:00 or 17:00 in Paris.
		got := find(t, search{schedule: office, memberTZ: new("Asia/Tokyo"), events: []calendars.Event{allDay(0)}})
		y, m, d := at(1, 0, 0).Date()
		slot(t, got, time.Date(y, m, d, 0, 0, 0, 0, tokyo), time.Date(y, m, d, 0, 30, 0, 0, tokyo))
	})

	t.Run("both the member and the caller are free", func(t *testing.T) {
		got := find(t, search{
			schedule:   office,
			events:     []calendars.Event{busy(at(0, 8, 0), at(0, 9, 0))},
			withCaller: true, callerEvents: []calendars.Event{
				busy(at(0, 9, 0), at(0, 10, 20)),
				busy(at(0, 10, 50), at(0, 12, 0)), // leaves 10:30–10:50, too short
			},
		})
		slot(t, got, at(0, 12, 0), at(0, 12, 30))
	})

	t.Run("the caller's all-day events in their own time zone", func(t *testing.T) {
		// Monday in Tokyo, for the caller, ends at 16:00 or 17:00 in Paris.
		got := find(t, search{
			schedule:   office,
			withCaller: true, callerTZ: new("Asia/Tokyo"), callerEvents: []calendars.Event{allDay(0)},
		})
		y, m, d := at(1, 0, 0).Date()
		slot(t, got, time.Date(y, m, d, 0, 0, 0, 0, tokyo), time.Date(y, m, d, 0, 30, 0, 0, tokyo))
	})

	t.Run("without working ranges, any time counts", func(t *testing.T) {
		got := find(t, search{events: []calendars.Event{busy(at(0, 0, 0), at(0, 1, 0))}})
		slot(t, got, at(0, 1, 0), at(0, 1, 30))
	})

	t.Run("none within the search", func(t *testing.T) {
		got := find(t, search{schedule: office, minutes: new(calendars.MaxFreeSlotMinutes)})
		assert.Nil(t, got.Start)
		assert.Nil(t, got.End)
		assert.Equal(t, calendars.MaxFreeSlotMinutes, got.Minutes)
	})

	t.Run("invalid lengths and starts", func(t *testing.T) {
		i, m := getInstance(t)
		for _, minutes := range []int{0, 7, 1445} {
			enabled(m, ws, true)
			_, errFree := i.NextFree(t.Context(), ws, member, new(minutes), nil, calendars.Actor{User: caller})
			require.ErrorIs(t, errFree, calendars.ErrInvalidDuration)
		}
		enabled(m, ws, true)
		_, errFree := i.NextFree(t.Context(), ws, member, new(30), new(time.Now().AddDate(2, 0, 0)),
			calendars.Actor{User: caller})
		require.ErrorIs(t, errFree, calendars.ErrInvalidFrom)
	})

	t.Run("a user who is not a member, and calendars off", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		m.workspaces.On("IsMember", mock.Anything, ws, member).Return(false, nil).Once()
		_, errFree := i.NextFree(t.Context(), ws, member, new(30), nil, calendars.Actor{User: caller})
		require.ErrorIs(t, errFree, calendars.ErrNoSuchMember)

		enabled(m, ws, false)
		_, errFree = i.NextFree(t.Context(), ws, member, new(30), nil, calendars.Actor{User: caller})
		require.ErrorIs(t, errFree, calendars.ErrDisabled)
	})
}
