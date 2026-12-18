package calendars_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

func TestInstance_Invite(t *testing.T) {
	ws, me, bob := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	c := testCalendar{ws: ws, id: types.NewIDV7Random(), owner: &me, name: new("Work")}

	t.Run("only active members are invited", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		m.workspaces.On("ActiveMembersIn", mock.Anything, ws, []types.IDV7{bob}).Return([]types.IDV7{}, nil).Once()
		_, err := i.CreateEvent(t.Context(), ws, c.id, calendars.EventParams{
			Title: "Review", Start: start, End: start.Add(time.Hour), Attendees: []types.IDV7{bob, me},
		}, calendars.Actor{User: me})
		require.ErrorIs(t, err, calendars.ErrInvalidAttendees)
	})

	t.Run("an event with attendees invites and mails them, the organizer left out", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		m.workspaces.On("ActiveMembersIn", mock.Anything, ws, []types.IDV7{bob}).Return([]types.IDV7{bob}, nil).Once()
		created := calendars.Event{Workspace: ws, ID: types.NewIDV7Random(), Calendar: c.id, Title: "Review",
			Start: start, End: start.Add(time.Hour), Busy: true, CreatedBy: &me}
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectCalendarForUpdate").WithArgs(ws, c.id).WillReturnRows(c.rows(m.write))
		m.write.ExpectQuery("-- name: CountCalendarEvents").WithArgs(ws, c.id).
			WillReturnRows(m.write.NewRows([]string{"count"}).AddRow(int64(0)))
		m.write.ExpectQuery("-- name: InsertCalendarEvent").WithArgs(anyArgs(23)...).
			WillReturnRows(eventRows(m.write, created))
		expectAttendees(m.write, ws, created.ID, nil)
		m.write.ExpectQuery("-- name: DeleteEventAttendeesNotIn").WithArgs(ws, created.ID, []types.IDV7{bob}).
			WillReturnRows(m.write.NewRows([]string{"user"}))
		m.write.ExpectExec("-- name: InsertEventAttendees").WithArgs(ws, created.ID, []types.IDV7{bob}).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		// The invitation mail.
		w := wsMocks.NewWorkspace(t)
		w.On("ID").Return(ws).Maybe()
		w.On("NullID").Return(types.NewNullIDV7FromIDV7(&ws)).Maybe()
		w.On("Name").Return("Acme").Maybe()
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.workspaces.On("Get", mock.Anything, ws, mock.Anything).Return(w, nil).Once()
		m.users.On("Get", mock.Anything, me, mock.Anything).Return(testhelpers.GetTestUser(t, me), nil).Once()
		m.users.On("Get", mock.Anything, bob, mock.Anything).Return(testhelpers.GetTestUser(t, bob), nil).Once()
		bobsCalendar := types.NewIDV7Random()
		m.write.ExpectQuery("-- name: DefaultCalendarID").WithArgs(ws, bob).
			WillReturnRows(m.write.NewRows([]string{"id"}).AddRow(bobsCalendar))
		m.mailing.On("NewMail", mock.Anything, mock.MatchedBy(func(msg *mailing.Message) bool {
			return msg.Recipient == bob && msg.Data.Action != nil &&
				msg.Data.Action.Link == "/calendar/"+bobsCalendar.String()+"/events/"+created.ID.String()
		}), mock.Anything).Return(types.NewIDV7Random(), nil).Once()
		// The invitation notification, from the organizer.
		m.notifications.On("Notify", mock.Anything, mock.Anything, mock.MatchedBy(func(p notifications.NotifyParams) bool {
			return p.Workspace == ws && p.Kind == calendars.NotificationInvitation &&
				assert.Equal(t, []types.IDV7{bob}, p.Users) && *p.Actor == me && p.Refresh &&
				p.Key == "calendar.invitation:"+created.ID.String() &&
				assert.JSONEq(t, `{"event":"`+created.ID.String()+`","calendar":"`+c.id.String()+`"}`, string(p.Data))
		})).
			Return([]types.IDV7{bob}, nil).
			Once()
		m.broker.On("Publish", mock.Anything, broker.ChannelCalendars, mock.MatchedBy(func(msg messages.Message) bool {
			e, ok := msg.(*messages.CalendarEvent)
			return ok && e.EventType == calendars.EventEventCreated && string(e.Data) != "" &&
				assert.Contains(t, string(e.Data), bob.String())
		}), mock.Anything, mock.Anything).Return(types.NewIDV7Random(), nil).Once()
		m.write.ExpectCommit()

		createdEvents := testhelpers.WatchMetric(t, "bp_calendars_events_created_total", "kind", "single")
		sent := testhelpers.WatchMetric(t, "bp_calendars_invitations_sent_total")
		_, err := i.CreateEvent(t.Context(), ws, c.id, calendars.EventParams{
			Title: "Review", Start: start, End: start.Add(time.Hour), Attendees: []types.IDV7{bob, me},
		}, calendars.Actor{User: me})
		require.NoError(t, err)
		sent(1)
		createdEvents(1)
	})
}

func TestInstance_Answer(t *testing.T) {
	ws, me, bob := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	cal := types.NewIDV7Random()
	series := calendars.Event{Workspace: ws, ID: types.NewIDV7Random(), Calendar: cal, Title: "Daily",
		Start: start, End: start.Add(15 * time.Minute), Busy: true, Recurrence: "FREQ=DAILY", CreatedBy: &me}

	t.Run("not when not invited", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectCalendarEvent :one").WithArgs(ws, series.ID).
			WillReturnRows(eventRows(m.write, series))
		m.write.ExpectQuery("-- name: IsEventAttendee").WithArgs(ws, series.ID, bob).
			WillReturnRows(m.write.NewRows([]string{"exists"}).AddRow(false))
		m.write.ExpectRollback()
		_, err := i.Answer(t.Context(), ws, series.ID, nil, repository.CalendarAnswerAccepted, "",
			calendars.Actor{User: bob})
		require.ErrorIs(t, err, calendars.ErrNotInvited)
	})

	t.Run("no answer is not an answer", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		_, err := i.Answer(t.Context(), ws, series.ID, nil, repository.CalendarAnswerNeedsAction, "",
			calendars.Actor{User: bob})
		require.ErrorIs(t, err, calendars.ErrInvalidAnswer)
	})

	t.Run("one occurrence is answered on its own", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		third := start.AddDate(0, 0, 2)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectCalendarEvent :one").WithArgs(ws, series.ID).
			WillReturnRows(eventRows(m.write, series))
		m.write.ExpectQuery("-- name: IsEventAttendee").WithArgs(ws, series.ID, bob).
			WillReturnRows(m.write.NewRows([]string{"exists"}).AddRow(true))
		m.write.ExpectQuery("-- name: AnswerOccurrence").
			WithArgs(ws, series.ID, bob, third, repository.CalendarAnswerDeclined, "Away that day").
			WillReturnRows(m.write.NewRows(attendeeColumns).AddRow(ws, series.ID, bob, pgtypeTime(&third),
				repository.CalendarAnswerDeclined, "Away that day", false, pgtypeTime(nil), time.Now()))
		// The organizer is told, once per attendee and occurrence.
		m.notifications.On("Notify", mock.Anything, mock.Anything, mock.MatchedBy(func(p notifications.NotifyParams) bool {
			return p.Kind == calendars.NotificationAnswer && assert.Equal(t, []types.IDV7{me}, p.Users) &&
				*p.Actor == bob && p.Refresh &&
				p.Key == fmt.Sprintf("calendar.answer:%s:%s:%d", series.ID, bob, third.Unix()) &&
				assert.JSONEq(t, fmt.Sprintf(
					`{"event":%q,"calendar":%q,"attendee":%q,"answer":"declined","occurrence":%q}`,
					series.ID, cal, bob, third.Format(time.RFC3339)), string(p.Data))
		})).
			Return([]types.IDV7{me}, nil).
			Once()
		expectLive(m, calendars.EventEventAnswered)
		m.write.ExpectCommit()
		// The event read back, as an attendee sees it.
		enabled(m, ws, true)
		owner := testCalendar{ws: ws, id: cal, owner: &me, name: new("Work"), private: true}
		m.read.ExpectQuery("-- name: SelectCalendarEvent :one").WithArgs(ws, series.ID).
			WillReturnRows(eventRows(m.read, series))
		m.read.ExpectQuery("-- name: SelectCalendar :one").WithArgs(ws, cal).WillReturnRows(owner.rows(m.read))
		m.read.ExpectQuery("-- name: SelectEventAttendees").WithArgs(ws, []types.IDV7{series.ID}).
			WillReturnRows(m.read.NewRows(attendeeColumns).
				AddRow(ws, series.ID, bob, pgtypeTime(nil), repository.CalendarAnswerAccepted, "", false,
					pgtypeTime(nil), time.Now()).
				AddRow(ws, series.ID, bob, pgtypeTime(&third), repository.CalendarAnswerDeclined, "Away that day",
					false, pgtypeTime(nil), time.Now()))
		expectExternal(m.read, ws, series.ID)

		answered := testhelpers.WatchMetric(t, "bp_calendars_invitations_answered_total", "answer", "declined")
		e, err := i.Answer(t.Context(), ws, series.ID, &third, repository.CalendarAnswerDeclined, "Away that day",
			calendars.Actor{User: bob})
		require.NoError(t, err)
		answered(1)
		assert.False(t, e.Masked, "an attendee sees the event, even on a private calendar")
		assert.Equal(t, "Daily", e.Title)
		require.Len(t, e.Attendees, 1)
		require.Len(t, e.OccurrenceAnswers, 1)
		assert.Equal(t, third, e.OccurrenceAnswers[0].Occurrence)
	})
}

func TestInstance_InvitationsInCalendars(t *testing.T) {
	ws, me, bob := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	bobs := testCalendar{ws: ws, id: types.NewIDV7Random(), owner: &bob, isDefault: true}
	accepted := calendars.Event{Workspace: ws, ID: types.NewIDV7Random(), Calendar: types.NewIDV7Random(),
		Title: "Review", Start: day.Add(9 * time.Hour), End: day.Add(10 * time.Hour), Busy: true, CreatedBy: &me}
	pending := accepted
	pending.ID, pending.Title = types.NewIDV7Random(), "Lunch"
	pending.Start, pending.End = day.Add(12*time.Hour), day.Add(13*time.Hour)

	expectRead := func(m *mocks) {
		enabled(m, ws, true)
		m.read.ExpectQuery("-- name: SelectCalendar :one").WithArgs(ws, bobs.id).WillReturnRows(bobs.rows(m.read))
		m.read.ExpectQuery("-- name: SelectCalendarEventsInRange").WithArgs(anyArgs(5)...).
			WillReturnRows(eventRows(m.read))
		m.read.ExpectQuery("-- name: SelectCalendarEventOverrides").WithArgs(anyArgs(5)...).
			WillReturnRows(eventRows(m.read))
		// A calendar shows the invitations its owner did not remove.
		m.read.ExpectQuery("-- name: SelectInvitationsInRange").WithArgs(ws, bob, false, pgxmock.AnyArg(),
			pgxmock.AnyArg(), pgxmock.AnyArg()).WillReturnRows(eventRows(m.read, accepted, pending))
		m.read.ExpectQuery("-- name: SelectEventOverridesOf").WithArgs(ws, pgxmock.AnyArg()).
			WillReturnRows(eventRows(m.read))
		m.read.ExpectQuery("-- name: SelectEventAttendees").WithArgs(ws, pgxmock.AnyArg()).
			WillReturnRows(m.read.NewRows(attendeeColumns).
				AddRow(ws, accepted.ID, bob, pgtypeTime(nil), repository.CalendarAnswerAccepted, "", false,
					pgtypeTime(nil), time.Now()).
				AddRow(ws, pending.ID, bob, pgtypeTime(nil), repository.CalendarAnswerNeedsAction, "", false,
					pgtypeTime(nil), time.Now()))
	}

	t.Run("the invited member sees both, busy once accepted", func(t *testing.T) {
		i, m := getInstance(t)
		expectRead(m)
		john := calendars.ExternalAttendee{ID: types.NewIDV7Random(), Email: "john@example.com",
			Answer: repository.CalendarAnswerAccepted}
		m.read.ExpectQuery("-- name: SelectExternalAttendees").
			WithArgs(ws, []types.IDV7{accepted.ID, pending.ID}).
			WillReturnRows(externalRows(m.read, ws, &accepted.ID, john))
		got, err := i.Events(t.Context(), ws, bobs.id, day, day.Add(24*time.Hour), calendars.Actor{User: bob})
		require.NoError(t, err)
		require.Len(t, got, 2)
		assert.Equal(t, []calendars.ExternalAttendee{john}, got[0].Details.External)
		assert.Empty(t, got[1].Details.External)
		assert.True(t, got[0].Invitation)
		assert.Equal(t, repository.CalendarAnswerAccepted, got[0].Answer)
		assert.True(t, got[0].Busy)
		require.NotNil(t, got[0].Details)
		assert.Equal(t, accepted.Calendar, got[0].Calendar)
		assert.False(t, got[1].Busy, "not answered yet: not busy")
	})

	t.Run("one's invitations, by answer, removed ones included", func(t *testing.T) {
		i, m := getInstance(t)
		expectList := func() {
			enabled(m, ws, true)
			m.read.ExpectQuery("-- name: SelectInvitationsInRange").WithArgs(ws, bob, true, pgxmock.AnyArg(),
				pgxmock.AnyArg(), pgxmock.AnyArg()).WillReturnRows(eventRows(m.read, accepted, pending))
			m.read.ExpectQuery("-- name: SelectEventOverridesOf").WithArgs(ws, pgxmock.AnyArg()).
				WillReturnRows(eventRows(m.read))
			m.read.ExpectQuery("-- name: SelectEventAttendees").WithArgs(ws, pgxmock.AnyArg()).
				WillReturnRows(m.read.NewRows(attendeeColumns).
					AddRow(ws, accepted.ID, bob, pgtypeTime(nil), repository.CalendarAnswerAccepted, "", false,
						pgtypeTime(nil), time.Now()).
					AddRow(ws, pending.ID, bob, pgtypeTime(nil), repository.CalendarAnswerNeedsAction, "", false,
						pgtypeTime(nil), time.Now()))
			m.read.ExpectQuery("-- name: SelectExternalAttendees").WithArgs(ws, pgxmock.AnyArg()).
				WillReturnRows(externalRows(m.read, ws, nil))
		}
		actor := calendars.Actor{User: bob}
		expectList()
		all, err := i.Invitations(t.Context(), ws, day, day.Add(24*time.Hour), nil, actor)
		require.NoError(t, err)
		require.Len(t, all, 2)
		require.NotNil(t, all[1].Details, "attendees read the whole event")

		expectList()
		answered, err := i.Invitations(t.Context(), ws, day, day.Add(24*time.Hour), []repository.CalendarAnswer{
			repository.CalendarAnswerAccepted, repository.CalendarAnswerTentative,
		}, actor)
		require.NoError(t, err)
		require.Len(t, answered, 1)
		assert.Equal(t, "Review", answered[0].Details.Title)

		enabled(m, ws, true)
		_, err = i.Invitations(t.Context(), ws, day, day.Add(24*time.Hour), []repository.CalendarAnswer{"maybe"}, actor)
		require.ErrorIs(t, err, calendars.ErrInvalidAnswer)
		enabled(m, ws, true)
		_, err = i.Invitations(t.Context(), ws, day, day.AddDate(2, 0, 0), nil, actor)
		require.ErrorIs(t, err, calendars.ErrInvalidRange)
	})

	t.Run("others see the accepted one as a busy slot only", func(t *testing.T) {
		i, m := getInstance(t)
		expectRead(m)
		got, err := i.Events(t.Context(), ws, bobs.id, day, day.Add(24*time.Hour), calendars.Actor{User: me})
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Nil(t, got[0].Details)
		assert.Equal(t, accepted.Start, got[0].Start)
	})
}

func TestInstance_RemoveInvitation(t *testing.T) {
	ws, me, bob := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	e := calendars.Event{Workspace: ws, ID: types.NewIDV7Random(), Calendar: types.NewIDV7Random(), Title: "Review",
		Start: start, End: start.Add(time.Hour), Busy: true, CreatedBy: &me}

	t.Run("declines it, and the organizer is told", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectCalendarEvent :one").
			WithArgs(ws, e.ID).
			WillReturnRows(eventRows(m.write, e))
		m.write.ExpectQuery("-- name: IsEventAttendee").WithArgs(ws, e.ID, bob).
			WillReturnRows(m.write.NewRows([]string{"exists"}).AddRow(true))
		m.write.ExpectExec("-- name: RemoveInvitation").WithArgs(ws, e.ID, bob).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.notifications.On("Notify", mock.Anything, mock.Anything, mock.MatchedBy(func(p notifications.NotifyParams) bool {
			return p.Kind == calendars.NotificationAnswer && assert.Equal(t, []types.IDV7{me}, p.Users) &&
				p.Key == fmt.Sprintf("calendar.answer:%s:%s", e.ID, bob) &&
				assert.Contains(t, string(p.Data), `"answer":"declined"`) &&
				assert.NotContains(t, string(p.Data), "occurrence")
		})).
			Return([]types.IDV7{me}, nil).
			Once()
		expectLive(m, calendars.EventEventAnswered)
		m.write.ExpectCommit()

		require.NoError(t, i.RemoveInvitation(t.Context(), ws, e.ID, calendars.Actor{User: bob}))
	})
}

func TestInstance_DescribeNotifications(t *testing.T) {
	ws, event := types.NewIDV7Random(), types.NewIDV7Random()
	e := calendars.Event{Workspace: ws, ID: event, Calendar: types.NewIDV7Random(), Title: "Review",
		Start: time.Now(), End: time.Now().Add(time.Hour)}
	describe := func(t *testing.T, kind, data, actor string) string {
		t.Helper()
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectCalendarEvent :one").WithArgs(ws, event).WillReturnRows(eventRows(m.read, e))
		n := notifications.Notification{Workspace: ws, Kind: kind, Data: []byte(data)}
		describe := i.DescribeAnswer
		switch kind {
		case calendars.NotificationInvitation:
			describe = i.DescribeInvitation
		case calendars.NotificationGuestWaiting:
			describe = i.DescribeGuestWaiting
		}
		line, ok := describe(t.Context(), nil, n, actor, i18n.DefaultLocale)
		require.True(t, ok)
		assert.Equal(t, "Review", line.Subject)
		assert.Equal(t, mailing.ItemEvent, line.Kind)
		return line.Text
	}

	t.Run("an invitation", func(t *testing.T) {
		data := `{"event":"` + event.String() + `"}`
		assert.Equal(t, "Ann invited you to Review", describe(t, calendars.NotificationInvitation, data, "Ann"))
		assert.Equal(t, "Invitation to Review", describe(t, calendars.NotificationInvitation, data, ""))
	})

	t.Run("the answer of someone invited by email", func(t *testing.T) {
		data := `{"event":"` + event.String() + `","answer":"accepted","external":{"email":"john@example.com"}}`
		assert.Equal(t, "john@example.com accepted Review", describe(t, calendars.NotificationAnswer, data, ""))
	})

	t.Run("someone invited by email waiting in the call", func(t *testing.T) {
		data := `{"event":"` + event.String() + `","external":{"email":"john@example.com"}}`
		assert.Equal(t, "john@example.com was waiting in the call of Review",
			describe(t, calendars.NotificationGuestWaiting, data, ""))
	})

	t.Run("each answer", func(t *testing.T) {
		for answer, line := range map[string]string{
			"accepted":  "Bob accepted Review",
			"declined":  "Bob declined Review",
			"tentative": "Bob answered maybe to Review",
		} {
			data := `{"event":"` + event.String() + `","answer":"` + answer + `"}`
			assert.Equal(t, line, describe(t, calendars.NotificationAnswer, data, "Bob"))
		}
	})
}
