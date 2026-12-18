package calendars_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	module "busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/resources/calendars"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_Calendars(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a default calendar never renamed has no name", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().Calendars(mock.Anything, ws, module.Actor{User: me}).Return([]module.Calendar{
			{ID: types.NewIDV7Random(), Kind: repository.CalendarKindPersonal, Owner: &me, Default: true,
				Visibility: repository.CalendarVisibilityPrivate, Access: module.AccessFull},
			{ID: types.NewIDV7Random(), Kind: repository.CalendarKindPersonal, Access: module.AccessBusy},
		}, nil).Once()
		resp, err := r.HandleGetCalendars(t.Context(), calendars.GetCalendarsInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false),
		})
		require.NoError(t, err)
		out, ok := resp.Response.(calendars.CalendarsOutput)
		require.True(t, ok)
		require.Len(t, out.List, 2)
		assert.Nil(t, out.List[0].Name)
		assert.True(t, out.List[0].Default)
		assert.Nil(t, out.List[1].Name, "another's private calendar has no name")
	})

	t.Run("a shared calendar passes the admin flag", func(t *testing.T) {
		r, m := getInstance(t)
		admin := module.Actor{User: me, WorkspaceAdmin: true}
		m.EXPECT().CreateCalendar(mock.Anything, ws, module.CalendarParams{
			Name: "Room A", Shared: true, NoOverlap: true, Visibility: new(repository.CalendarVisibilityPrivate),
		}, admin).Return(module.Calendar{Name: "Room A", Kind: repository.CalendarKindShared}, nil).Once()
		resp, err := r.HandlePostCalendar(t.Context(), calendars.PostCalendarInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, true), Name: "Room A", Shared: true, NoOverlap: true,
			Visibility: new("private"),
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
	})
}

func Test_Resource_Events(t *testing.T) {
	ws, me, cal, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	t.Run("busy slots come without details", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().Events(mock.Anything, ws, cal, from, from.AddDate(0, 0, 7), module.Actor{User: me}).
			Return([]module.Occurrence{
				{Event: id, Start: from, End: from.Add(time.Hour), Busy: true,
					Status: repository.CalendarEventStatusConfirmed},
			}, nil).Once()
		resp, err := r.HandleGetEvents(t.Context(), calendars.GetEventsInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: cal, From: &from, To: new(from.AddDate(0, 0, 7)),
		})
		require.NoError(t, err)
		out, ok := resp.Response.(calendars.OccurrencesOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		assert.Nil(t, out.List[0].Details)
	})

	t.Run("a change of one occurrence passes its scope and start", func(t *testing.T) {
		r, m := getInstance(t)
		at := from.Add(9 * time.Hour)
		m.EXPECT().UpdateEvent(mock.Anything, ws, id, module.ScopeOne, &at, module.UpdateEventParams{
			Title: new("Moved"), Status: new(repository.CalendarEventStatusTentative),
		}, module.Actor{User: me}).Return(module.Event{ID: types.NewIDV7Random()}, nil).Once()
		_, err := r.HandlePatchEvent(t.Context(), calendars.PatchEventInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: id, Scope: "one", Occurrence: &at,
			Title: new("Moved"), Status: new("tentative"),
		})
		require.NoError(t, err)
	})

	t.Run("calendar errors map to REST errors", func(t *testing.T) {
		cases := []struct {
			err error
			typ resterrors.ErrorType
		}{
			{module.ErrDisabled, resterrors.Forbidden},
			{module.ErrForbidden, resterrors.Forbidden},
			{module.ErrNoSuchEvent, resterrors.NotFound},
			{module.ErrNoSuchCalendar, resterrors.NotFound},
			{module.ErrOverlap, resterrors.Conflict},
			{module.ErrTooManyEvents, resterrors.Conflict},
			{module.ErrInvalidEvent, resterrors.InvalidRequest},
			{module.ErrInvalidRecurrence, resterrors.InvalidRequest},
			{module.ErrInvalidOccurrence, resterrors.InvalidRequest},
			{workhours.ErrOutsideWorkHours, resterrors.OutsideWorkHours},
		}
		for _, c := range cases {
			r, m := getInstance(t)
			m.EXPECT().DeleteEvent(mock.Anything, ws, id, module.Scope(""), (*time.Time)(nil), mock.Anything).
				Return(c.err).Once()
			_, err := r.HandleDeleteEvent(t.Context(), calendars.DeleteEventInput{
				AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: id,
			})
			assert.Equal(t, c.typ, restType(t, err), c.err.Error())
		}
	})
}

func Test_Resource_Answers(t *testing.T) {
	ws, me, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	at := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)

	t.Run("an answer to one occurrence", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().Answer(mock.Anything, ws, id, &at, repository.CalendarAnswerTentative, "Maybe",
			module.Actor{User: me}).Return(module.Event{ID: id, Attendees: []module.Attendee{
			{User: me, Answer: repository.CalendarAnswerAccepted},
		}}, nil).Once()
		resp, err := r.HandlePutAnswer(t.Context(), calendars.PutAnswerInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: id, Answer: "tentative", Comment: "Maybe",
			Occurrence: &at,
		})
		require.NoError(t, err)
		out, ok := resp.Response.(calendars.EventOutput)
		require.True(t, ok)
		require.Len(t, out.Attendees, 1)
		assert.Equal(t, "accepted", out.Attendees[0].Answer)
	})

	t.Run("invitation errors map to REST errors", func(t *testing.T) {
		for err, typ := range map[error]resterrors.ErrorType{
			module.ErrNotInvited:       resterrors.Forbidden,
			module.ErrInvalidAnswer:    resterrors.InvalidRequest,
			module.ErrInvalidAttendees: resterrors.InvalidRequest,
		} {
			r, m := getInstance(t)
			m.EXPECT().RemoveInvitation(mock.Anything, ws, id, mock.Anything).Return(err).Once()
			_, got := r.HandleDeleteAnswer(t.Context(), calendars.EventInput{
				AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: id,
			})
			assert.Equal(t, typ, restType(t, got), err.Error())
		}
	})
}

func Test_Resource_Stats(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	jan1 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	t.Run("a year's figures", func(t *testing.T) {
		r, m := getInstance(t)
		buckets := make([]float64, 12)
		buckets[1] = 3.5
		m.EXPECT().Stats(mock.Anything, ws, module.PeriodYear, jan1, "Europe/Paris", module.Actor{User: me}).
			Return(module.PeriodStats{Buckets: buckets, Events: 4, Hours: 3.5}, nil).Once()
		resp, err := r.HandleGetStats(t.Context(), calendars.GetStatsInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), Period: "year", Start: "2026-01-01",
			TimeZone: "Europe/Paris",
		})
		require.NoError(t, err)
		out, ok := resp.Response.(calendars.StatsOutput)
		require.True(t, ok)
		assert.Len(t, out.Buckets, 12)
		assert.Equal(t, uint(4), out.Events)
		assert.InDelta(t, 3.5, out.Hours, 0.001)
	})

	t.Run("bad starts and time zones are 422, calendars off 403", func(t *testing.T) {
		for err, typ := range map[error]resterrors.ErrorType{
			module.ErrInvalidPeriod:   resterrors.InvalidRequest,
			module.ErrInvalidTimeZone: resterrors.InvalidRequest,
			module.ErrDisabled:        resterrors.Forbidden,
		} {
			r, m := getInstance(t)
			m.EXPECT().Stats(mock.Anything, ws, module.PeriodMonth, mock.Anything, "UTC", mock.Anything).
				Return(module.PeriodStats{}, err).Once()
			_, got := r.HandleGetStats(t.Context(), calendars.GetStatsInput{
				AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), Period: "month", Start: "2026-11-02",
				TimeZone: "UTC",
			})
			assert.Equal(t, typ, restType(t, got), err.Error())
		}
	})
}

func Test_Resource_NextFree(t *testing.T) {
	ws, me, member := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	start := time.Date(2026, 12, 14, 13, 30, 0, 0, time.UTC)

	t.Run("the slot, at the workspace's length when none is given", func(t *testing.T) {
		r, m := getInstance(t)
		until := start.AddDate(0, 0, 30)
		m.EXPECT().NextFree(mock.Anything, ws, member, (*int)(nil), (*time.Time)(nil), module.Actor{User: me}).
			Return(module.FreeSlot{
				Start: new(start), End: new(start.Add(30 * time.Minute)), Minutes: 30, SearchedUntil: until,
			}, nil).Once()
		resp, err := r.HandleGetNextFree(t.Context(), calendars.NextFreeInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), User: member,
		})
		require.NoError(t, err)
		out, ok := resp.Response.(calendars.NextFreeOutput)
		require.True(t, ok)
		assert.Equal(t, start, *out.Start)
		assert.Equal(t, start.Add(30*time.Minute), *out.End)
		assert.Equal(t, 30, out.Duration)
		assert.Equal(t, until, out.SearchedUntil)
	})

	t.Run("a length given is passed on, and no slot is null", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().NextFree(mock.Anything, ws, member, new(60), new(start), module.Actor{User: me}).
			Return(module.FreeSlot{Minutes: 60, SearchedUntil: start}, nil).Once()
		resp, err := r.HandleGetNextFree(t.Context(), calendars.NextFreeInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), User: member, Duration: 60, From: new(start),
		})
		require.NoError(t, err)
		out, ok := resp.Response.(calendars.NextFreeOutput)
		require.True(t, ok)
		assert.Nil(t, out.Start)
		assert.Nil(t, out.End)
	})

	t.Run("errors", func(t *testing.T) {
		for err, typ := range map[error]resterrors.ErrorType{
			module.ErrDisabled:        resterrors.Forbidden,
			module.ErrNoSuchMember:    resterrors.NotFound,
			module.ErrInvalidDuration: resterrors.InvalidRequest,
			module.ErrInvalidFrom:     resterrors.InvalidRequest,
		} {
			r, m := getInstance(t)
			m.EXPECT().NextFree(mock.Anything, ws, member, new(7), (*time.Time)(nil), mock.Anything).
				Return(module.FreeSlot{}, err).Once()
			_, got := r.HandleGetNextFree(t.Context(), calendars.NextFreeInput{
				AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), User: member, Duration: 7,
			})
			assert.Equal(t, typ, restType(t, got), err.Error())
		}
	})
}
