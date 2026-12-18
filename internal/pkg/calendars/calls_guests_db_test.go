package calendars_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/pkg/types"
)

// callGuests keeps, as the guests do, who may join the calls of events.
type callGuests struct {
	last    guests.EventGuests
	allowed map[types.IDV7]map[string]bool
}

// guestAccess lets the people invited by email join calls.
func (f *externalFlow) guestAccess() *callGuests {
	g := &callGuests{allowed: map[types.IDV7]map[string]bool{}}
	set := func(_ context.Context, _ pgx.Tx, e guests.EventGuests, invite bool) (map[string]string, error) {
		g.last = e
		tokens := map[string]string{}
		before, now := g.allowed[e.Event], map[string]bool{}
		for _, email := range e.Emails {
			if !before[email] && !invite {
				continue
			}
			if now[email] = true; !before[email] {
				tokens[email] = "call-" + email
			}
		}
		g.allowed[e.Event] = now
		return tokens, nil
	}
	f.m.guests.On("SetEventGuests", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(set).Maybe()
	link := func(_ context.Context, _ pgx.Tx, _, event types.IDV7, emails []string) (map[string]string, error) {
		tokens := map[string]string{}
		for _, email := range emails {
			if g.allowed[event][email] {
				tokens[email] = "again-" + event.String() + "-" + email
			}
		}
		return tokens, nil
	}
	f.m.guests.On("LinkEventGuests", mock.Anything, mock.Anything, f.ws, mock.Anything, mock.Anything).
		Return(link).Maybe()
	return g
}

func invites(emails ...string) []calendars.ExternalInvite {
	var out []calendars.ExternalInvite
	for _, e := range emails {
		out = append(out, calendars.ExternalInvite{Email: e})
	}
	return out
}

func Test_Event_CallJoiners(t *testing.T) {
	event := func(choices ...*bool) calendars.Event {
		e := calendars.Event{CallEnabled: true}
		for _, c := range choices {
			e.External = append(e.External, calendars.ExternalAttendee{ID: types.NewIDV7Random(), CanJoinCall: c})
		}
		return e
	}
	yes, no := new(true), new(false)
	for name, c := range map[string]struct {
		e    calendars.Event
		want int
	}{
		"nobody chosen, 5 at most": {event(nil, nil, nil, nil, nil), 5},
		"nobody chosen, more":      {event(nil, nil, nil, nil, nil, nil), 0},
		"some chosen":              {event(yes, nil, no), 1},
		"one refused":              {event(no, nil), 0},
	} {
		assert.Len(t, c.e.CallJoiners(), c.want, name)
		c.e.CallEnabled = false
		assert.Empty(t, c.e.CallJoiners(), name)
		c.e.CallEnabled, c.e.Status = true, repository.CalendarEventStatusCancelled
		assert.Empty(t, c.e.CallJoiners(), name)
	}
}

func Test_Instance_CallGuests_SQL(t *testing.T) {
	start := time.Now().UTC().Truncate(time.Second).Add(time.Hour)

	t.Run("the invitation has their link", func(t *testing.T) {
		f := newExternalFlow(t)
		g := f.guestAccess()
		f.m.workspaceSettings.On("Bool", mock.Anything, f.ws, chats.WorkspaceEnabled).Return(true, nil).Maybe()
		e, err := f.CreateEvent(t.Context(), f.ws, f.cal, calendars.EventParams{
			Title: "Review", Start: start, End: start.Add(time.Hour), CallEnabled: true,
			External: invites("cleo@example.com"),
		}, f.me)
		require.NoError(t, err)
		mails := f.sent()
		require.Len(t, mails, 1)
		assert.Contains(t, mails[0].Data.Action.Link, "/guest/call?locale=")
		assert.Contains(t, mails[0].Data.Action.Link, "#t=call-cleo@example.com")
		assert.Len(t, mails[0].Data.Choices, 3)
		file := unfolded(mails[0].Data.Calendar)
		link := "https://acme.busy.test" + mails[0].Data.Action.Link
		assert.Contains(t, file, "\r\nURL:"+link+"\r\n")
		assert.Contains(t, file, "\r\nDESCRIPTION:Join the call: "+link+"\\n")
		assert.True(t, start.Add(13*time.Hour).Equal(g.last.ExpiresAt))
		assert.Equal(t, &f.me.User, g.last.InvitedBy)

		// Changed: they keep it. A new one gets theirs.
		_, err = f.UpdateEvent(t.Context(), f.ws, e.ID, "", nil, calendars.UpdateEventParams{
			Title: new("Retro"), External: new(invites("cleo@example.com", "dan@example.com")),
		}, f.me)
		require.NoError(t, err)
		mails = f.sent()
		require.Len(t, mails, 2)
		for _, mail := range mails {
			if mail.Address == "dan@example.com" {
				assert.Contains(t, mail.Data.Action.Link, "#t=call-dan@example.com")
				assert.Contains(t, unfolded(mail.Data.Calendar), "#t=call-dan@example.com\r\n")
				assert.NotContains(t, unfolded(mail.Data.Calendar), "cleo@example.com", "only their own link")
			} else {
				assert.Nil(t, mail.Data.Action)
				assert.Contains(t, unfolded(mail.Data.Calendar), "#t=again-"+e.ID.String()+"-cleo@example.com\r\n",
					"another link, as the file replaces the one they have")
			}
		}

		// Chosen: the others lose it, without a mail.
		changed, err := f.UpdateEvent(t.Context(), f.ws, e.ID, "", nil, calendars.UpdateEventParams{
			External: new([]calendars.ExternalInvite{
				{
					Email:       "cleo@example.com",
					CanJoinCall: new(false),
				},
				{Email: "dan@example.com", CanJoinCall: new(true)},
			}),
		}, f.me)
		require.NoError(t, err)
		assert.Equal(t, map[string]bool{"dan@example.com": true}, g.allowed[e.ID])
		assert.Len(t, changed.CallJoiners(), 1)
		assert.Empty(t, f.sent())

		// Allowed later: a mail for it only, and the other choice stays.
		_, err = f.UpdateEvent(t.Context(), f.ws, e.ID, "", nil, calendars.UpdateEventParams{
			External: new([]calendars.ExternalInvite{
				{Email: "cleo@example.com", CanJoinCall: new(true)}, {Email: "dan@example.com"},
			}),
		}, f.me)
		require.NoError(t, err)
		assert.Len(t, g.allowed[e.ID], 2)
		mails = f.sent()
		require.Len(t, mails, 1)
		assert.Equal(t, "cleo@example.com", mails[0].Address)
		assert.Empty(t, mails[0].Data.Choices)
		assert.Contains(t, mails[0].Data.Lead, "Retro")
		assert.Contains(t, unfolded(mails[0].Data.Calendar), "#t=call-cleo@example.com\r\n")

		// Turned off, then deleted.
		_, err = f.UpdateEvent(t.Context(), f.ws, e.ID, "", nil,
			calendars.UpdateEventParams{CallEnabled: new(false)}, f.me)
		require.NoError(t, err)
		assert.Empty(t, g.allowed[e.ID])
		_, err = f.UpdateEvent(t.Context(), f.ws, e.ID, "", nil,
			calendars.UpdateEventParams{CallEnabled: new(true)}, f.me)
		require.NoError(t, err)
		assert.Len(t, g.allowed[e.ID], 2)
		require.NoError(t, f.DeleteEvent(t.Context(), f.ws, e.ID, "", nil, f.me))
		assert.Empty(t, g.allowed[e.ID])
	})

	t.Run("5 at most", func(t *testing.T) {
		f := newExternalFlow(t)
		g := f.guestAccess()
		f.m.workspaceSettings.On("Bool", mock.Anything, f.ws, chats.WorkspaceEnabled).Return(true, nil).Maybe()
		var list []calendars.ExternalInvite
		for n := range 6 {
			list = append(list, calendars.ExternalInvite{Email: fmt.Sprintf("%d@e.co", n), CanJoinCall: new(true)})
		}
		params := calendars.EventParams{
			Title: "Review", Start: start, End: start.Add(time.Hour), CallEnabled: true, External: list,
		}
		_, err := f.CreateEvent(t.Context(), f.ws, f.cal, params, f.me)
		require.ErrorIs(t, err, guests.ErrTooManyCallGuests)
		params.External = list[:5]
		e, err := f.CreateEvent(t.Context(), f.ws, f.cal, params, f.me)
		require.NoError(t, err)
		_, err = f.UpdateEvent(t.Context(), f.ws, e.ID, "", nil, calendars.UpdateEventParams{External: &list}, f.me)
		require.ErrorIs(t, err, guests.ErrTooManyCallGuests)
		list[5].CanJoinCall = nil
		_, err = f.UpdateEvent(t.Context(), f.ws, e.ID, "", nil, calendars.UpdateEventParams{External: &list}, f.me)
		require.NoError(t, err)
		assert.Len(t, g.allowed[e.ID], 5, "someone new is not chosen")
	})

	t.Run("this and the following ones: a link for each series", func(t *testing.T) {
		f := newExternalFlow(t)
		g := f.guestAccess()
		f.m.workspaceSettings.On("Bool", mock.Anything, f.ws, chats.WorkspaceEnabled).Return(true, nil).Maybe()
		f.m.chats.On("MoveEventCalls", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)
		e, err := f.CreateEvent(t.Context(), f.ws, f.cal, calendars.EventParams{
			Title:       "Review",
			Start:       start,
			End:         start.Add(time.Hour),
			Recurrence:  "FREQ=DAILY",
			CallEnabled: true,
			External: []calendars.ExternalInvite{
				{Email: "cleo@example.com", CanJoinCall: new(true)},
				{Email: "dan@e.co"},
			},
		}, f.me)
		require.NoError(t, err)
		assert.True(t, guests.NoEnd.Equal(g.last.ExpiresAt))
		f.sent()
		next, err := f.UpdateEvent(t.Context(), f.ws, e.ID, calendars.ScopeFollowing, new(start.AddDate(0, 0, 2)),
			calendars.UpdateEventParams{Location: new("Room 2")}, f.me)
		require.NoError(t, err)
		want := map[string]bool{"cleo@example.com": true}
		assert.Equal(t, want, g.allowed[e.ID], "until the end of the former series")
		assert.Equal(t, want, g.allowed[next.ID], "with the choices made")
		mails := f.sent()
		require.Len(t, mails, 2)
		for _, mail := range mails {
			file := unfolded(mail.Data.Calendar)
			assert.Equal(t, 2, strings.Count(file, "BEGIN:VEVENT"))
			if mail.Address != "cleo@example.com" {
				assert.Nil(t, mail.Data.Action)
				assert.NotContains(t, file, "URL:")
				continue
			}
			assert.NotNil(t, mail.Data.Action)
			assert.Contains(
				t,
				file,
				"#t=again-"+e.ID.String()+"-cleo@example.com\r\n",
				"the former series keeps its own",
			)
			assert.Contains(t, file, "#t=call-cleo@example.com\r\n")
		}

		// An occurrence deleted: what is left of the series keeps its link.
		f.m.chats.On("EndEventCalls", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(nil).Maybe()
		require.NoError(t, f.DeleteEvent(t.Context(), f.ws, next.ID, calendars.ScopeOne,
			new(start.AddDate(0, 0, 3)), f.me))
		mails = f.sent()
		require.Len(t, mails, 2)
		for _, mail := range mails {
			assert.Equal(t, mail.Address == "cleo@example.com",
				strings.Contains(unfolded(mail.Data.Calendar), "URL:https://acme.busy.test/guest/call?"))
		}

		// The series deleted: no link.
		require.NoError(t, f.DeleteEvent(t.Context(), f.ws, next.ID, calendars.ScopeAll, nil, f.me))
		mails = f.sent()
		require.Len(t, mails, 2)
		for _, mail := range mails {
			assert.NotContains(t, mail.Data.Calendar, "URL:")
		}
	})
}

func Test_Instance_GuestEventCall_SQL(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)

	t.Run("from its start to 12 hours after its end", func(t *testing.T) {
		for name, c := range map[string]struct {
			start time.Time
			open  bool
			err   error
		}{
			"before": {now.Add(10 * time.Minute), false, nil},
			"during": {now.Add(-time.Minute), true, nil},
			"late":   {now.Add(-12*time.Hour - 30*time.Minute), true, nil},
			"over":   {now.Add(-14 * time.Hour), false, guests.ErrCallEnded},
		} {
			t.Run(name, func(t *testing.T) {
				f := newExternalFlow(t)
				e := f.withCall(t, "", c.start)
				f.m.chats.On("EventCalls", mock.Anything, f.ws, e.ID).Return(nil, nil).Maybe()
				got, err := f.GuestEventCall(t.Context(), f.ws, e.ID)
				require.ErrorIs(t, err, c.err)
				assert.Equal(t, c.open, got.Open)
				if c.open {
					assert.True(t, c.start.Equal(got.Occurrence))
				}
				if !c.open && c.err == nil {
					require.NotNil(t, got.OpensAt)
					assert.True(t, c.start.Equal(*got.OpensAt))
				}
			})
		}
	})

	t.Run("a series opens the call going on, else the last started", func(t *testing.T) {
		f := newExternalFlow(t)
		first := now.Add(-5 * time.Hour)
		e := f.withCall(t, "FREQ=HOURLY;INTERVAL=2;COUNT=20", first)
		second, third := first.Add(2*time.Hour), first.Add(4*time.Hour)
		calls := []chats.Call{
			{ID: types.NewIDV7Random(), Occurrence: &first}, {ID: types.NewIDV7Random(), Occurrence: &second},
		}
		f.m.chats.On("EventCalls", mock.Anything, f.ws, e.ID).Return(calls, nil).Once()
		got, err := f.GuestEventCall(t.Context(), f.ws, e.ID)
		require.NoError(t, err)
		require.NotNil(t, got.Call)
		assert.Equal(t, calls[1].ID, got.Call.ID, "the last started of those going on")
		assert.Equal(t, []types.IDV7{calls[0].ID, calls[1].ID}, got.Ongoing)
		assert.True(t, second.Equal(got.Occurrence), "that of the call")
		f.m.chats.On("EventCalls", mock.Anything, f.ws, e.ID).Return(nil, nil).Once()
		got, err = f.GuestEventCall(t.Context(), f.ws, e.ID)
		require.NoError(t, err)
		assert.True(t, got.Open)
		assert.Nil(t, got.Call)
		assert.True(t, third.Equal(got.Occurrence), "the last started")
		assert.True(t, third.Before(now))
	})

	t.Run("the next one of a series", func(t *testing.T) {
		f := newExternalFlow(t)
		start := now.AddDate(0, 0, 1)
		e := f.withCall(t, "FREQ=DAILY;COUNT=3", start)
		require.NoError(t, f.DeleteEvent(t.Context(), f.ws, e.ID, calendars.ScopeOne, &start, f.me))
		got, err := f.GuestEventCall(t.Context(), f.ws, e.ID)
		require.NoError(t, err)
		require.NotNil(t, got.OpensAt)
		assert.True(t, start.AddDate(0, 0, 1).Equal(*got.OpensAt), "the first is skipped")
	})

	t.Run("none", func(t *testing.T) {
		f := newExternalFlow(t)
		_, err := f.GuestEventCall(t.Context(), f.ws, types.NewIDV7Random())
		require.ErrorIs(t, err, guests.ErrCallEnded)
		e := f.create(t, "", now)
		_, err = f.GuestEventCall(t.Context(), f.ws, e.ID)
		require.ErrorIs(t, err, guests.ErrCallEnded, "without a call")
	})
}

func Test_Instance_GuestWaiting_SQL(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	// told returns what the organizer was told of guests waiting.
	told := func(f *externalFlow) []notifications.NotifyParams {
		var out []notifications.NotifyParams
		for _, c := range f.m.notifications.Calls {
			if p, ok := c.Arguments.Get(2).(notifications.NotifyParams); ok &&
				p.Kind == calendars.NotificationGuestWaiting {
				out = append(out, p)
			}
		}
		return out
	}
	waiting := func(f *externalFlow, event types.IDV7, email string, occurrence time.Time) guests.WaitingGuest {
		return guests.WaitingGuest{
			Workspace: f.ws, Event: event, Occurrence: occurrence, Guest: types.NewIDV7Random(), Email: email,
		}
	}

	t.Run("the organizer is told, once per occurrence", func(t *testing.T) {
		f := newExternalFlow(t)
		f.guestAccess()
		f.m.workspaceSettings.On("Bool", mock.Anything, f.ws, chats.WorkspaceEnabled).Return(true, nil).Maybe()
		start := now.Add(-time.Minute)
		e, err := f.CreateEvent(t.Context(), f.ws, f.cal, calendars.EventParams{
			Title: "Review", Start: start, End: start.Add(time.Hour), CallEnabled: true,
			External: invites("cleo@example.com"),
		}, f.me)
		require.NoError(t, err)
		require.Len(t, e.External, 1)
		g := waiting(f, e.ID, "cleo@example.com", start)
		f.m.cache.On("Incr", mock.Anything, fmt.Sprintf("calendars_guest_waiting:%s:%s:%d", e.ID, g.Guest, start.Unix()),
			5*time.Minute).
			Return(int64(1)).
			Once()
		require.NoError(t, f.GuestWaiting(t.Context(), g))
		got := told(f)
		require.Len(t, got, 1)
		assert.Equal(t, []types.IDV7{f.me.User}, got[0].Users)
		assert.Nil(t, got[0].Actor)
		assert.False(t, got[0].Refresh)
		assert.Equal(
			t,
			fmt.Sprintf("calendar.guest_waiting:%s:%s:%d", e.ID, e.External[0].ID, start.Unix()),
			got[0].Key,
		)
		assert.JSONEq(t, fmt.Sprintf(`{"event":%q,"calendar":%q,"external":{"id":%q,"email":"cleo@example.com"}}`,
			e.ID, f.cal, e.External[0].ID), string(got[0].Data))

		// Still waiting: let go through the cache.
		f.m.cache.On("Incr", mock.Anything, mock.Anything, mock.Anything).Return(int64(2)).Once()
		require.NoError(t, f.GuestWaiting(t.Context(), g))
		assert.Len(t, told(f), 1)
	})

	t.Run("the occurrence of a series", func(t *testing.T) {
		f := newExternalFlow(t)
		f.guestAccess()
		f.m.workspaceSettings.On("Bool", mock.Anything, f.ws, chats.WorkspaceEnabled).Return(true, nil).Maybe()
		start := now.Add(-time.Minute)
		e, err := f.CreateEvent(t.Context(), f.ws, f.cal, calendars.EventParams{
			Title: "Review", Start: start, End: start.Add(time.Hour), CallEnabled: true, Recurrence: "FREQ=DAILY",
			External: invites("cleo@example.com"),
		}, f.me)
		require.NoError(t, err)
		f.m.cache.On("Incr", mock.Anything, mock.Anything, mock.Anything).Return(int64(1)).Once()
		require.NoError(t, f.GuestWaiting(t.Context(), waiting(f, e.ID, "cleo@example.com", start)))
		got := told(f)
		require.Len(t, got, 1)
		assert.Contains(t, string(got[0].Data), fmt.Sprintf(`"occurrence":"%s"`, start.Format(time.RFC3339)))
	})

	t.Run("nobody told for someone not invited, or an event gone", func(t *testing.T) {
		f := newExternalFlow(t)
		f.m.workspaceSettings.On("Bool", mock.Anything, f.ws, chats.WorkspaceEnabled).Return(true, nil).Maybe()
		e := f.withCall(t, "", now.Add(-time.Minute))
		f.m.cache.On("Incr", mock.Anything, mock.Anything, mock.Anything).Return(int64(1)).Twice()
		require.NoError(t, f.GuestWaiting(t.Context(), waiting(f, e.ID, "dan@example.com", now)))
		require.NoError(t, f.GuestWaiting(t.Context(), waiting(f, types.NewIDV7Random(), "dan@example.com", now)))
		assert.Empty(t, told(f))
	})
}

func Test_Instance_FloodedGuests_SQL(t *testing.T) {
	f := newExternalFlow(t)
	f.guestAccess()
	start := time.Now().Add(time.Hour)
	e := f.create(t, "", start, "ann@e.co", "bob@e.co")
	assert.Len(t, f.sent(), 2)
	f.flooded = map[string]bool{"ann@e.co": true}
	update := func(p calendars.UpdateEventParams) {
		t.Helper()
		_, err := f.UpdateEvent(t.Context(), f.ws, e.ID, "", nil, p, f.me)
		require.NoError(t, err)
	}
	update(calendars.UpdateEventParams{Title: new("Retro")})
	mails := f.sent()
	require.Len(t, mails, 1)
	assert.Equal(t, "bob@e.co", mails[0].Address)
	update(calendars.UpdateEventParams{External: new(invites("ann@e.co", "cleo@e.co"))})
	mails = f.sent()
	require.Len(t, mails, 2, "who is invited, and who is not any more")
}
