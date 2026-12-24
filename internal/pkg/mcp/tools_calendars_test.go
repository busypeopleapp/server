package mcp_test

import (
	"maps"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/mcp"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/pkg/types"
)

func Test_CreateEvent_ByEmail(t *testing.T) {
	calendar, colleague := types.NewIDV7Random(), types.NewIDV7Random()
	args := map[string]any{
		"calendar": calendar.String(), "title": "Review",
		"start": "2026-03-02T10:00:00Z", "end": "2026-03-02T11:00:00Z",
		"attendees": []string{"Bob@example.com", "John.Smith@Gmail.com"},
	}
	known := func(m *mocks) {
		m.workspaces.On("ActiveMembersByEmail", mock.Anything, mock.Anything,
			[]string{"bob@example.com", "john.smith@gmail.com"}).
			Return(map[string]types.IDV7{"bob@example.com": colleague}, nil).Once()
	}

	t.Run("a member's address invites the member, another one is mailed", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite, mcp.ScopeInvite)
		m.expectToolCall()
		m.expectNicknames(false)
		known(m)
		m.calendars.On("CreateEvent", mock.Anything, mock.Anything, calendar,
			mock.MatchedBy(func(p calendars.EventParams) bool {
				return assert.ObjectsAreEqual([]types.IDV7{colleague}, p.Attendees) &&
					assert.ObjectsAreEqual([]calendars.ExternalInvite{{Email: "john.smith@gmail.com"}}, p.External)
			}), mock.Anything).
			Return(calendars.Event{
				ID: types.NewIDV7Random(), Calendar: calendar, Title: "Review",
				External: []calendars.ExternalAttendee{
					{Email: "john.smith@gmail.com", Answer: repository.CalendarAnswerNeedsAction},
				},
			}, nil).Once()
		var out mcp.Event
		res := call(t, h, "create_event", args, &out)
		require.False(t, res.IsError, toolText(res))
		assert.Equal(t, []mcp.ExternalAttendee{{Email: "john.smith@gmail.com", Answer: "needs_action"}},
			out.ExternalAttendees)
	})

	t.Run("not without the permission", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		known(m)
		res := call(t, h, "create_event", args, nil)
		assert.True(t, res.IsError)
		assert.Contains(t, toolText(res), "john.smith@gmail.com")
		assert.NotContains(t, toolText(res), "bob@example.com")
		assert.Contains(t, toolText(res), "reconnect")
		assert.Equal(t, oauth.OutcomeDenied, m.calls[0].Outcome)
	})

	t.Run("past the limit of the day", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite, mcp.ScopeInvite)
		m.expectToolCall()
		known(m)
		m.calendars.On("CreateEvent", mock.Anything, mock.Anything, calendar, mock.Anything, mock.Anything).
			Return(calendars.Event{}, &guests.LimitError{Limit: 100}).Once()
		res := call(t, h, "create_event", args, nil)
		assert.True(t, res.IsError)
		assert.Contains(t, toolText(res), "tomorrow")
	})

	t.Run("not an address", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite, mcp.ScopeInvite)
		m.expectToolCall()
		res := call(t, h, "create_event", map[string]any{
			"calendar": calendar.String(), "title": "Review", "start": "2026-03-02T10:00:00Z",
			"end": "2026-03-02T11:00:00Z", "attendees": []string{"john@"},
		}, nil)
		assert.True(t, res.IsError)
		assert.Contains(t, toolText(res), "not an email address")
	})
}

func Test_UpdateEvent_KeepsExternal(t *testing.T) {
	// Who is already invited by email stays without the permission, as they
	// are, even if they have become a member.
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	m.expectNicknames(false)
	event := types.NewIDV7Random()
	before := calendars.Event{ID: event, Title: "Review", External: []calendars.ExternalAttendee{
		{Email: "john@example.com"}, {Email: "ann@example.com"},
	}}
	m.calendars.On("Event", mock.Anything, mock.Anything, event, mock.Anything).Return(before, nil).Once()
	m.workspaces.On("ActiveMembersByEmail", mock.Anything, mock.Anything, []string{"john@example.com"}).
		Return(map[string]types.IDV7{"john@example.com": types.NewIDV7Random()}, nil).Once()
	m.calendars.On("UpdateEvent", mock.Anything, mock.Anything, event, mock.Anything, (*time.Time)(nil),
		mock.MatchedBy(func(p calendars.UpdateEventParams) bool {
			return p.Attendees != nil && len(*p.Attendees) == 0 && p.External != nil &&
				assert.ObjectsAreEqual([]calendars.ExternalInvite{{Email: "john@example.com"}}, *p.External)
		}), mock.Anything).Return(before, nil).Once()
	res := call(t, h, "update_event", map[string]any{
		"event": event.String(), "attendees": []string{"john@example.com"},
	}, nil)
	require.False(t, res.IsError, toolText(res))
}

func Test_Event_Call(t *testing.T) {
	calendar, event := types.NewIDV7Random(), types.NewIDV7Random()
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	m.expectNicknames(false)
	m.calendars.On("CreateEvent", mock.Anything, mock.Anything, calendar,
		mock.MatchedBy(func(p calendars.EventParams) bool { return p.CallEnabled }), mock.Anything).
		Return(calendars.Event{ID: event, Calendar: calendar, Title: "Review", CallEnabled: true}, nil).Once()
	var out mcp.Event
	res := call(t, h, "create_event", map[string]any{
		"calendar": calendar.String(), "title": "Review", "call": true,
		"start": "2026-03-02T10:00:00Z", "end": "2026-03-02T11:00:00Z",
	}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.True(t, out.HasCall)

	for err, text := range map[error]string{
		calendars.ErrAllDayCall:     "all-day",
		calendars.ErrOccurrenceCall: "scope all",
		calendars.ErrCallsDisabled:  "chats",
	} {
		h, m = getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		m.calendars.On("UpdateEvent", mock.Anything, mock.Anything, event, mock.Anything, (*time.Time)(nil),
			mock.MatchedBy(func(p calendars.UpdateEventParams) bool { return p.CallEnabled != nil && !*p.CallEnabled }),
			mock.Anything).Return(calendars.Event{}, err).Once()
		res = call(t, h, "update_event", map[string]any{"event": event.String(), "call": false}, nil)
		assert.True(t, res.IsError)
		assert.Contains(t, toolText(res), text)
	}
}

func Test_Event_CallGuests(t *testing.T) {
	calendar, event := types.NewIDV7Random(), types.NewIDV7Random()
	six := []string{"1@e.co", "2@e.co", "3@e.co", "4@e.co", "5@e.co", "6@e.co"}
	create := func(t *testing.T, args map[string]any, scopes ...oauth.Scope) (*mocks, func(out any) string) {
		t.Helper()
		h, m := getHandler(t)
		m.expectCaller(t, false, append(scopes, mcp.ScopeRead, mcp.ScopeWrite)...)
		m.expectToolCall()
		m.workspaces.On("ActiveMembersByEmail", mock.Anything, mock.Anything, mock.Anything).
			Return(map[string]types.IDV7{}, nil).Maybe()
		in := map[string]any{
			"calendar": calendar.String(), "title": "Review", "call": true, "start": "2026-03-02T10:00:00Z",
			"end": "2026-03-02T11:00:00Z",
		}
		maps.Copy(in, args)
		return m, func(out any) string { return toolText(call(t, h, "create_event", in, out)) }
	}

	t.Run("too many to all join: asks who does", func(t *testing.T) {
		_, run := create(t, map[string]any{"attendees": six}, mcp.ScopeInvite)
		assert.Contains(t, run(nil), "call_guests")
	})

	t.Run("chosen, and told why they cannot join", func(t *testing.T) {
		for _, off := range []error{nil, &guests.UnavailableError{By: guests.StoppedByWorkspace}} {
			m, run := create(t, map[string]any{"attendees": six, "call_guests": []string{"2@E.co"}}, mcp.ScopeInvite)
			m.expectNicknames(false)
			m.calendars.On("CreateEvent", mock.Anything, mock.Anything, calendar,
				mock.MatchedBy(func(p calendars.EventParams) bool {
					return len(p.External) == 6 && *p.External[1].CanJoinCall && !*p.External[0].CanJoinCall
				}), mock.Anything).
				Return(calendars.Event{ID: event, CallEnabled: true, External: []calendars.ExternalAttendee{
					{ID: types.NewIDV7Random(), Email: "2@e.co", CanJoinCall: new(true)},
					{ID: types.NewIDV7Random(), Email: "3@e.co", CanJoinCall: new(false)},
				}}, nil).Once()
			m.guests.On("Availability", mock.Anything, mock.Anything).Return(off).Once()
			var out mcp.Event
			run(&out)
			require.Len(t, out.ExternalAttendees, 2)
			assert.Equal(t, off == nil, *out.ExternalAttendees[0].JoinsCall)
			assert.False(t, *out.ExternalAttendees[1].JoinsCall)
			assert.Equal(t, off != nil, out.CallNote != "")
		}
	})

	t.Run("refused choices", func(t *testing.T) {
		for text, args := range map[string]map[string]any{
			"not among": {"attendees": six[:1], "call_guests": []string{"9@e.co"}},
			"at most 5": {"attendees": six, "call_guests": six},
			"no call":   {"attendees": six[:1], "call_guests": six[:1], "call": false},
		} {
			_, run := create(t, args, mcp.ScopeInvite)
			assert.Contains(t, run(nil), text)
		}
	})

	t.Run("a call turned on lets in who is invited already, with the permission", func(t *testing.T) {
		before := calendars.Event{ID: event, External: []calendars.ExternalAttendee{
			{ID: types.NewIDV7Random(), Email: "1@e.co"},
		}}
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		m.calendars.On("Event", mock.Anything, mock.Anything, event, mock.Anything).Return(before, nil).Once()
		res := call(t, h, "update_event", map[string]any{"event": event.String(), "call": true}, nil)
		assert.True(t, res.IsError)
		assert.Contains(t, toolText(res), "1@e.co")

		h, m = getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite, mcp.ScopeInvite)
		m.expectToolCall()
		m.expectNicknames(false)
		m.calendars.On("Event", mock.Anything, mock.Anything, event, mock.Anything).Return(before, nil).Once()
		m.calendars.On("UpdateEvent", mock.Anything, mock.Anything, event, mock.Anything, (*time.Time)(nil),
			mock.MatchedBy(func(p calendars.UpdateEventParams) bool { return *p.CallEnabled && p.External == nil }),
			mock.Anything).Return(calendars.Event{ID: event, CallEnabled: true}, nil).Once()
		res = call(t, h, "update_event", map[string]any{"event": event.String(), "call": true}, nil)
		assert.False(t, res.IsError, toolText(res))
	})
}

func Test_DeleteEvent(t *testing.T) {
	id := types.NewIDV7Random()
	occurrence := time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)
	at := occurrence.Format(time.RFC3339)
	single := calendars.Event{ID: id, Title: "Review"}
	series := calendars.Event{ID: id, Title: "Review", Recurrence: "FREQ=WEEKLY"}
	changed := calendars.Event{ID: id, Title: "Review", Parent: new(types.NewIDV7Random())}

	for _, tt := range []struct {
		name   string
		event  calendars.Event
		args   map[string]any
		scope  calendars.Scope
		refuse string
	}{
		{name: "an event", event: single, scope: calendars.ScopeAll},
		{name: "a series, told so", event: series, args: map[string]any{"scope": "all"}, scope: calendars.ScopeAll},
		{name: "a series, not told", event: series, refuse: "this event repeats"},
		{name: "one, of no occurrence", event: series, args: map[string]any{"scope": "one"}, refuse: "this event repeats"},
		{name: "an occurrence", event: series, args: map[string]any{"occurrence": at}, scope: calendars.ScopeOne},
		{
			name: "an occurrence and the next", event: series,
			args: map[string]any{"occurrence": at, "scope": "following"}, scope: calendars.ScopeFollowing,
		},
		{name: "an occurrence changed on its own", event: changed, scope: calendars.ScopeOne},
		{name: "an unknown scope", event: single, args: map[string]any{"scope": "some"}, refuse: "scope is"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h, m := getHandler(t)
			m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
			m.expectToolCall()
			m.calendars.On("Event", mock.Anything, mock.Anything, id, mock.Anything).Return(tt.event, nil).Once()
			args := map[string]any{"event": id.String()}
			maps.Copy(args, tt.args)
			if tt.refuse != "" {
				res := call(t, h, "delete_event", args, nil)
				assert.True(t, res.IsError)
				assert.Contains(t, toolText(res), tt.refuse)
				return
			}
			m.calendars.On("DeleteEvent", mock.Anything, mock.Anything, id, tt.scope,
				mock.MatchedBy(func(o *time.Time) bool {
					return (o != nil) == (args["occurrence"] != nil) && (o == nil || o.Equal(occurrence))
				}), calendars.Actor{User: userID}).Return(nil).Once()
			var out mcp.DeleteEventOutput
			res := call(t, h, "delete_event", args, &out)
			require.False(t, res.IsError, toolText(res))
			assert.Equal(t, mcp.DeleteEventOutput{
				Deleted: true, Event: id.String(), Title: "Review", Scope: string(tt.scope),
			}, out)
		})
	}

	t.Run("not one of a calendar the user may not change", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		m.calendars.On("Event", mock.Anything, mock.Anything, id, mock.Anything).Return(single, nil).Once()
		m.calendars.On("DeleteEvent", mock.Anything, mock.Anything, id, mock.Anything, mock.Anything, mock.Anything).
			Return(calendars.ErrForbidden).Once()
		res := call(t, h, "delete_event", map[string]any{"event": id.String()}, nil)
		assert.True(t, res.IsError)
		assert.Equal(t, oauth.OutcomeDenied, m.calls[0].Outcome)
	})
}
