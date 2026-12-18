package calendars_test

import (
	"bytes"
	"crypto/sha256"
	"testing"
	"time"

	"github.com/emersion/go-ical"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
	usersMocks "busypeople.tech/server/testhelpers/mocks/internals/users"
)

var feedColumns = []string{
	"workspace", "id", "user", "calendar", "project", "token_hash", "created_at", "last_used_at",
}

// expectFeed expects the feed of `token` to be read: `user`'s, of a
// calendar or a project, a member of the workspace (not an admin) with
// calendars on.
func expectFeed(t *testing.T, m *mocks, ws, user types.IDV7, calendar, project *types.IDV7, token string) {
	t.Helper()
	sum := sha256.Sum256([]byte(token))
	m.read.ExpectQuery("-- name: SelectFeedByToken").WithArgs(sum[:]).
		WillReturnRows(m.read.NewRows(feedColumns).AddRow(ws, types.NewIDV7Random(), user,
			types.NewNullIDV7FromIDV7(calendar), types.NewNullIDV7FromIDV7(project), sum[:], time.Now(),
			pgtypeTime(nil)))
	served(t, m, ws, repository.WorkspaceStateActive)
	m.workspaces.On("IsMember", mock.Anything, ws, user).Return(true, nil).Once()
	m.workspaces.On("IsAdmin", mock.Anything, ws, user).Return(false, nil).Once()
}

// testUser is a user named `name` (none when empty), reading English.
func testUser(t *testing.T, name string) *usersMocks.User {
	t.Helper()
	u := usersMocks.NewUser(t)
	u.On("Locale").Return(i18n.DefaultLocale).Maybe()
	var nick *string
	if name != "" {
		nick = &name
	}
	u.On("GetNames", mock.Anything, mock.Anything).Return(users.Names{NickName: nick}, nil).Maybe()
	return u
}

// decode reads a feed and its events by summary.
func decode(t *testing.T, content []byte) (*ical.Calendar, map[string][]ical.Event) {
	t.Helper()
	cal, err := ical.NewDecoder(bytes.NewReader(content)).Decode()
	require.NoError(t, err)
	out := map[string][]ical.Event{}
	for _, e := range cal.Events() {
		summary, _ := e.Props.Text(ical.PropSummary)
		out[summary] = append(out[summary], e)
	}
	return cal, out
}

func TestInstance_FeedContent(t *testing.T) {
	ws, me, bob := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	paris, locErr := time.LoadLocation("Europe/Paris")
	require.NoError(t, locErr)

	t.Run("unknown tokens, members who left, locked workspaces and calendars off are not served", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectFeedByToken").WithArgs(pgxmock.AnyArg()).WillReturnError(errNoRows)
		missing := testhelpers.WatchMetric(t, "bp_calendars_feeds_fetches_total", "result", "not_found")
		_, err := i.FeedContent(t.Context(), "nope")
		require.ErrorIs(t, err, calendars.ErrNoSuchFeed)
		missing(1)

		cal := types.NewIDV7Random()
		sum := sha256.Sum256([]byte("left"))
		m.read.ExpectQuery("-- name: SelectFeedByToken").WithArgs(sum[:]).
			WillReturnRows(m.read.NewRows(feedColumns).AddRow(ws, types.NewIDV7Random(), me,
				types.NewNullIDV7FromIDV7(&cal), types.NewNullIDV7FromIDV7(nil), sum[:], time.Now(), pgtypeTime(nil)))
		served(t, m, ws, repository.WorkspaceStateActive)
		m.workspaces.On("IsMember", mock.Anything, ws, me).Return(false, nil).Once()
		_, err = i.FeedContent(t.Context(), "left")
		require.ErrorIs(t, err, calendars.ErrNoSuchFeed)

		m.read.ExpectQuery("-- name: SelectFeedByToken").WithArgs(sum[:]).
			WillReturnRows(m.read.NewRows(feedColumns).AddRow(ws, types.NewIDV7Random(), me,
				types.NewNullIDV7FromIDV7(&cal), types.NewNullIDV7FromIDV7(nil), sum[:], time.Now(), pgtypeTime(nil)))
		served(t, m, ws, repository.WorkspaceStateLocked)
		_, err = i.FeedContent(t.Context(), "left")
		require.ErrorIs(t, err, calendars.ErrNoSuchFeed, "a locked workspace serves no feed")

		m.read.ExpectQuery("-- name: SelectFeedByToken").WithArgs(sum[:]).
			WillReturnRows(m.read.NewRows(feedColumns).AddRow(ws, types.NewIDV7Random(), me,
				types.NewNullIDV7FromIDV7(&cal), types.NewNullIDV7FromIDV7(nil), sum[:], time.Now(), pgtypeTime(nil)))
		enabled(m, ws, false)
		_, err = i.FeedContent(t.Context(), "left")
		require.ErrorIs(t, err, calendars.ErrNoSuchFeed)
	})

	t.Run("no feed is served without calendar sync, by plan or by admins", func(t *testing.T) {
		i, m := getInstance(t)
		cal := types.NewIDV7Random()
		sum := sha256.Sum256([]byte("kept"))
		for _, s := range []sync{syncOffByPlan, syncOffByAdmin} {
			m.read.ExpectQuery("-- name: SelectFeedByToken").WithArgs(sum[:]).
				WillReturnRows(m.read.NewRows(feedColumns).AddRow(ws, types.NewIDV7Random(), me,
					types.NewNullIDV7FromIDV7(&cal), types.NewNullIDV7FromIDV7(nil), sum[:], time.Now(),
					pgtypeTime(nil)))
			synced(m, ws, s)
			_, err := i.FeedContent(t.Context(), "kept")
			require.ErrorIs(t, err, calendars.ErrNoSuchFeed)
		}
	})

	t.Run("a default calendar: series, changes, answers and invitations", func(t *testing.T) {
		i, m := getInstance(t)
		c := testCalendar{ws: ws, id: types.NewIDV7Random(), owner: &me, isDefault: true, private: true}
		expectFeed(t, m, ws, me, &c.id, nil, "secret")
		m.read.ExpectQuery("-- name: SelectCalendar").WithArgs(ws, c.id).WillReturnRows(c.rows(m.read))
		m.users.On("Get", mock.Anything, me).Return(testUser(t, "Me"), nil)
		m.users.On("Get", mock.Anything, bob).Return(testUser(t, "Bob"), nil)

		at := func(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 0, 0, 0, paris) }
		series := calendars.Event{Workspace: ws, ID: types.NewIDV7Random(), Calendar: c.id, UID: "weekly@test",
			Title: "Weekly", Start: at(7, 9).UTC(), End: at(7, 10).UTC(), TimeZone: "Europe/Paris", Busy: true,
			Recurrence: "FREQ=WEEKLY", ExDates: []time.Time{at(14, 9).UTC()}, CreatedBy: &me}
		moved := series
		moved.ID, moved.Parent, moved.RecurrenceID = types.NewIDV7Random(), &series.ID, new(at(21, 9).UTC())
		moved.Start, moved.End, moved.Recurrence, moved.ExDates = at(21, 15).UTC(), at(21, 16).UTC(), "", nil
		secret := calendars.Event{Workspace: ws, ID: types.NewIDV7Random(), Calendar: c.id, Title: "Doctor",
			Start: at(8, 12).UTC(), End: at(8, 13).UTC(), Busy: true, Private: true, Description: "check-up"}
		m.read.ExpectQuery("-- name: SelectCalendarEventsInRange").WithArgs(anyArgs(5)...).
			WillReturnRows(eventRows(m.read, series, secret))
		m.read.ExpectQuery("-- name: SelectCalendarEventOverrides").WithArgs(anyArgs(5)...).
			WillReturnRows(eventRows(m.read, moved))
		invitation := calendars.Event{Workspace: ws, ID: types.NewIDV7Random(), Calendar: types.NewIDV7Random(),
			Title: "Bob's review", Start: at(9, 14).UTC(), End: at(9, 15).UTC(), Busy: true, CreatedBy: &bob}
		m.read.ExpectQuery("-- name: SelectInvitationsInRange").WithArgs(anyArgs(6)...).
			WillReturnRows(eventRows(m.read, invitation))
		m.read.ExpectQuery("-- name: SelectEventOverridesOf").WithArgs(ws, []types.IDV7{invitation.ID}).
			WillReturnRows(eventRows(m.read))
		declinedAt := at(28, 9).UTC()
		m.read.ExpectQuery("-- name: SelectEventAttendees").WithArgs(ws, pgxmock.AnyArg()).
			WillReturnRows(m.read.NewRows(attendeeColumns).
				AddRow(ws, series.ID, bob, pgtypeTime(nil), repository.CalendarAnswerTentative, "", false,
					pgtypeTime(nil), time.Now()).
				AddRow(ws, series.ID, bob, pgtypeTime(&declinedAt), repository.CalendarAnswerDeclined, "", false,
					pgtypeTime(nil), time.Now()).
				AddRow(ws, invitation.ID, me, pgtypeTime(nil), repository.CalendarAnswerAccepted, "", false,
					pgtypeTime(nil), time.Now()))
		m.write.ExpectExec("-- name: TouchFeed").WithArgs(ws, pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))

		served := testhelpers.WatchMetric(t, "bp_calendars_feeds_fetches_total", "result", "served")
		content, err := i.FeedContent(t.Context(), "secret")
		require.NoError(t, err)
		served(1)
		for line := range bytes.SplitSeq(content, []byte("\r\n")) {
			assert.LessOrEqual(t, len(line), 75, "lines are folded: %q", line)
		}
		cal, events := decode(t, content)
		name, _ := cal.Props.Text("X-WR-CALNAME")
		assert.Equal(t, "Default", name)

		require.Len(t, events["Weekly"], 3, "the series, its moved occurrence, and the one Bob declined")
		var main, movedEv, declined *ical.Event
		for k := range events["Weekly"] {
			e := &events["Weekly"][k]
			rid := e.Props.Get(ical.PropRecurrenceID)
			switch {
			case rid == nil:
				main = e
			case rid.Value == "20261221T090000":
				movedEv = e
			case rid.Value == "20261228T090000":
				declined = e
			}
		}
		require.NotNil(t, main)
		assert.Equal(t, "weekly@test", main.Props.Get(ical.PropUID).Value)
		start := main.Props.Get(ical.PropDateTimeStart)
		assert.Equal(t, "Europe/Paris", start.Params.Get(ical.ParamTimezoneID))
		assert.Equal(t, "20261207T090000", start.Value)
		assert.Equal(t, "FREQ=WEEKLY", main.Props.Get(ical.PropRecurrenceRule).Value)
		assert.Equal(t, "20261214T090000", main.Props.Get(ical.PropExceptionDates).Value)
		attendee := main.Props.Get(ical.PropAttendee)
		require.NotNil(t, attendee)
		assert.Equal(t, "urn:uuid:"+bob.String(), attendee.Value)
		assert.Equal(t, "Bob", attendee.Params.Get(ical.ParamCommonName))
		assert.Equal(t, "TENTATIVE", attendee.Params.Get(ical.ParamParticipationStatus))
		assert.Equal(t, "urn:uuid:"+me.String(), main.Props.Get(ical.PropOrganizer).Value)
		require.NotNil(t, movedEv)
		assert.Equal(t, "weekly@test", movedEv.Props.Get(ical.PropUID).Value)
		assert.Equal(t, "20261221T150000", movedEv.Props.Get(ical.PropDateTimeStart).Value)
		require.NotNil(t, declined)
		assert.Equal(t, "DECLINED",
			declined.Props.Get(ical.PropAttendee).Params.Get(ical.ParamParticipationStatus))

		require.Len(t, events["Doctor"], 1, "the owner sees their private event")
		assert.Equal(t, "PRIVATE", events["Doctor"][0].Props.Get(ical.PropClass).Value)
		desc, _ := events["Doctor"][0].Props.Text(ical.PropDescription)
		assert.Equal(t, "check-up", desc)

		require.Len(t, events["Bob's review"], 1, "the invitation")
		inv := events["Bob's review"][0]
		assert.Equal(t, "OPAQUE", inv.Props.Get(ical.PropTransparency).Value, "accepted")
		assert.Equal(t, "ACCEPTED", inv.Props.Get(ical.PropAttendee).Params.Get(ical.ParamParticipationStatus))
	})

	t.Run("a shared calendar: others' private events as busy slots", func(t *testing.T) {
		i, m := getInstance(t)
		c := testCalendar{ws: ws, id: types.NewIDV7Random(), name: new("Room")}
		expectFeed(t, m, ws, me, &c.id, nil, "room")
		m.read.ExpectQuery("-- name: SelectCalendar").WithArgs(ws, c.id).WillReturnRows(c.rows(m.read))
		m.users.On("Get", mock.Anything, me).Return(testUser(t, ""), nil)
		start := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
		busy := calendars.Event{Workspace: ws, ID: types.NewIDV7Random(), Calendar: c.id, Title: "Interview",
			Location: "Room 1", Start: start, End: start.Add(time.Hour), Busy: true, Private: true}
		free := busy
		free.ID, free.Title, free.Busy = types.NewIDV7Random(), "Optional", false
		m.read.ExpectQuery("-- name: SelectCalendarEventsInRange").WithArgs(anyArgs(5)...).
			WillReturnRows(eventRows(m.read, busy, free))
		m.read.ExpectQuery("-- name: SelectCalendarEventOverrides").WithArgs(anyArgs(5)...).
			WillReturnRows(eventRows(m.read))
		m.read.ExpectQuery("-- name: SelectEventAttendees").WithArgs(ws, pgxmock.AnyArg()).
			WillReturnRows(m.read.NewRows(attendeeColumns))
		m.write.ExpectExec("-- name: TouchFeed").WithArgs(ws, pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("UPDATE", 0))

		built := testhelpers.WatchMetric(t, "bp_calendars_feeds_build_duration_seconds")
		content, err := i.FeedContent(t.Context(), "room")
		require.NoError(t, err)
		built(1)
		cal, events := decode(t, content)
		name, _ := cal.Props.Text("X-WR-CALNAME")
		assert.Equal(t, "Room", name)
		assert.Len(t, cal.Events(), 1, "the free private event is left out")
		require.Len(t, events["Busy"], 1)
		assert.Nil(t, events["Busy"][0].Props.Get(ical.PropLocation))
		assert.NotContains(t, string(content), "Interview")
	})

	t.Run("an empty calendar is still a calendar", func(t *testing.T) {
		i, m := getInstance(t)
		c := testCalendar{ws: ws, id: types.NewIDV7Random(), owner: &me, name: new("Empty")}
		expectFeed(t, m, ws, me, &c.id, nil, "empty")
		m.read.ExpectQuery("-- name: SelectCalendar").WithArgs(ws, c.id).WillReturnRows(c.rows(m.read))
		m.users.On("Get", mock.Anything, me).Return(testUser(t, ""), nil)
		m.read.ExpectQuery("-- name: SelectCalendarEventsInRange").WithArgs(anyArgs(5)...).
			WillReturnRows(eventRows(m.read))
		m.read.ExpectQuery("-- name: SelectCalendarEventOverrides").WithArgs(anyArgs(5)...).
			WillReturnRows(eventRows(m.read))
		m.read.ExpectQuery("-- name: SelectEventAttendees").WithArgs(ws, pgxmock.AnyArg()).
			WillReturnRows(m.read.NewRows(attendeeColumns))
		m.write.ExpectExec("-- name: TouchFeed").WithArgs(ws, pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))

		content, err := i.FeedContent(t.Context(), "empty")
		require.NoError(t, err)
		cal, _ := decode(t, content)
		assert.Empty(t, cal.Events())
	})

	t.Run("a project calendar: due dates and sprints as all-day items", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		expectFeed(t, m, ws, me, nil, &id, "project")
		p := projectsMocks.NewProject(t)
		p.On("Workspace").Return(ws).Maybe()
		p.On("Private").Return(false).Maybe()
		p.On("ID").Return(id).Maybe()
		p.On("Name").Return("Apollo").Maybe()
		p.On("MilestonesEnabled").Return(false).Once()
		p.On("Sprints").Return(projects.SprintSettings{}).Once()
		m.projects.On("Get", mock.Anything, id).Return(p, nil).Once()
		m.users.On("Get", mock.Anything, me).Return(testUser(t, ""), nil)
		due := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
		m.projects.On("ListTasks", mock.Anything, mock.Anything).Return([]projects.Task{
			{ID: types.NewIDV7Random(), Number: 42, Name: "Ship it", DueDate: &due, CompletedAt: new(due)},
		}, int64(1), nil).Once()
		m.write.ExpectExec("-- name: TouchFeed").WithArgs(ws, pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))

		content, err := i.FeedContent(t.Context(), "project")
		require.NoError(t, err)
		cal, events := decode(t, content)
		name, _ := cal.Props.Text("X-WR-CALNAME")
		assert.Equal(t, "Apollo", name)
		require.Len(t, events["✓ #42 Ship it"], 1)
		task := events["✓ #42 Ship it"][0]
		assert.Equal(t, "20261210", task.Props.Get(ical.PropDateTimeStart).Value)
		assert.Equal(t, "20261211", task.Props.Get(ical.PropDateTimeEnd).Value)
	})
}

func TestInstance_CreateFeed(t *testing.T) {
	ws, me, bob := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("only the owner exports a personal calendar, and not busy slots", func(t *testing.T) {
		i, m := getInstance(t)
		for _, c := range []testCalendar{
			{ws: ws, id: types.NewIDV7Random(), owner: &bob, name: new("Bob's public")},
			{ws: ws, id: types.NewIDV7Random(), name: new("Private room"), private: true},
		} {
			synced(m, ws, syncOn)
			m.read.ExpectQuery("-- name: SelectCalendar").WithArgs(ws, c.id).WillReturnRows(c.rows(m.read))
			_, _, err := i.CreateFeed(t.Context(), ws, calendars.FeedTarget{Calendar: &c.id},
				calendars.Actor{User: me})
			require.ErrorIs(t, err, calendars.ErrForbidden)
		}
	})

	t.Run("a feed of one's calendar gets a token, kept hashed", func(t *testing.T) {
		i, m := getInstance(t)
		c := testCalendar{ws: ws, id: types.NewIDV7Random(), owner: &me, name: new("Work")}
		synced(m, ws, syncOn)
		m.read.ExpectQuery("-- name: SelectCalendar").WithArgs(ws, c.id).WillReturnRows(c.rows(m.read))
		var hash []byte
		m.write.ExpectQuery("-- name: UpsertCalendarFeed").WithArgs(ws, me, c.id, pgxmock.AnyArg()).
			WillReturnRows(m.write.NewRows(feedColumns).AddRow(ws, types.NewIDV7Random(), me,
				types.NewNullIDV7FromIDV7(&c.id), types.NewNullIDV7FromIDV7(nil), hash, time.Now(), pgtypeTime(nil)))
		f, token, err := i.CreateFeed(t.Context(), ws, calendars.FeedTarget{Calendar: &c.id}, calendars.Actor{User: me})
		require.NoError(t, err)
		assert.Len(t, token, 43)
		assert.Equal(t, c.id, *f.Calendar)
	})

	t.Run("none is made without calendar sync, by plan or by admins", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		synced(m, ws, syncOffByPlan)
		_, _, err := i.CreateFeed(t.Context(), ws, calendars.FeedTarget{Calendar: &id}, calendars.Actor{User: me})
		require.ErrorIs(t, err, calendars.ErrNotInPlan)

		synced(m, ws, syncOffByAdmin)
		_, _, err = i.CreateFeed(t.Context(), ws, calendars.FeedTarget{Calendar: &id}, calendars.Actor{User: me})
		require.ErrorIs(t, err, calendars.ErrSyncDisabled)
	})

	t.Run("revoking a feed one does not have", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		enabled(m, ws, true)
		m.write.ExpectExec("-- name: DeleteProjectFeed").WithArgs(ws, me, id).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		err := i.DeleteFeed(t.Context(), ws, calendars.FeedTarget{Project: &id}, calendars.Actor{User: me})
		require.ErrorIs(t, err, calendars.ErrNoSuchFeed)
	})
}
