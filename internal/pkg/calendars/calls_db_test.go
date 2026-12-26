package calendars_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// withCall creates an event, or a series, with a call.
func (f *externalFlow) withCall(t *testing.T, recurrence string, start time.Time) calendars.Event {
	t.Helper()
	f.m.workspaceSettings.On("Bool", mock.Anything, f.ws, chats.WorkspaceEnabled).Return(true, nil).Maybe()
	e, err := f.CreateEvent(t.Context(), f.ws, f.cal, calendars.EventParams{
		Title: "Review", Start: start, End: start.Add(time.Hour), Recurrence: recurrence, CallEnabled: true,
	}, f.me)
	require.NoError(t, err)
	require.True(t, e.CallEnabled)
	f.m.chats.On("SetEventCallRights", mock.Anything, mock.Anything, f.me.User, true).Maybe()
	return e
}

func Test_Instance_EventCall_SQL(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)

	t.Run("from 15 minutes before its start to 12 hours after its end", func(t *testing.T) {
		for name, c := range map[string]struct {
			start time.Time
			state calendars.CallState
		}{
			"early":     {now.Add(20 * time.Minute), calendars.CallEarly},
			"just open": {now.Add(14 * time.Minute), calendars.CallOpen},
			"late":      {now.Add(-12*time.Hour - 50*time.Minute), calendars.CallOpen},
			"over":      {now.Add(-13*time.Hour - time.Minute), calendars.CallOver},
		} {
			t.Run(name, func(t *testing.T) {
				f := newExternalFlow(t)
				e := f.withCall(t, "", c.start)
				target := chats.EventTarget{Workspace: f.ws, Event: e.ID}
				f.m.chats.On("EventCalls", mock.Anything, f.ws, e.ID).Return(nil, nil).Once()
				got, err := f.EventCall(t.Context(), f.ws, e.ID, nil, f.me)
				require.NoError(t, err)
				assert.Equal(t, c.state, got.State)
				assert.True(t, c.start.Add(-15*time.Minute).Equal(got.OpensAt))
				assert.True(t, c.start.Add(13*time.Hour).Equal(got.ClosesAt))

				if c.state == calendars.CallOpen {
					f.m.chats.On("StartEventCall", mock.Anything, target, repository.ChatCallKindVideo, "web", f.me.User).
						Return(chats.CallAccess{}, nil).
						Once()
					f.m.chats.On("JoinEventCall", mock.Anything, target, "web", f.me.User).
						Return(chats.CallAccess{}, nil).Once()
				}
				_, err = f.StartCall(t.Context(), f.ws, e.ID, nil, repository.ChatCallKindVideo, "web", f.me)
				_, joinErr := f.JoinCall(t.Context(), f.ws, e.ID, nil, "web", f.me)
				require.Equal(t, err, joinErr)
				switch c.state {
				case calendars.CallEarly:
					var early *calendars.CallNotOpenError
					require.ErrorAs(t, err, &early)
					assert.True(t, got.OpensAt.Equal(early.OpensAt))
				case calendars.CallOver:
					require.ErrorIs(t, err, calendars.ErrCallOver)
				case calendars.CallOpen, calendars.CallOngoing:
					require.NoError(t, err)
				}
			})
		}
	})

	t.Run("for its creator and attendees, ended by its creator", func(t *testing.T) {
		f := newExternalFlow(t)
		e := f.withCall(t, "", now)
		bob := types.NewIDV7Random()
		_, err := f.tx.Exec(t.Context(),
			`INSERT INTO users (id, email, instance_admin, active) VALUES ($1, $2, FALSE, TRUE)`,
			bob, bob.String()+"@busy.test")
		require.NoError(t, err)
		other := calendars.Actor{User: bob}
		_, err = f.StartCall(t.Context(), f.ws, e.ID, nil, repository.ChatCallKindVideo, "web", other)
		require.ErrorIs(t, err, calendars.ErrNotInvited)
		require.ErrorIs(t, f.EndCall(t.Context(), f.ws, e.ID, nil, other), calendars.ErrNotInvited)

		_, err = f.tx.Exec(t.Context(),
			`INSERT INTO calendars_attendees (workspace, event, "user") VALUES ($1, $2, $3)`, f.ws, e.ID, bob)
		require.NoError(t, err)
		target := chats.EventTarget{Workspace: f.ws, Event: e.ID}
		f.m.chats.On("EndEventCall", mock.Anything, target, bob, false).Return(chats.ErrForbidden).Once()
		require.ErrorIs(t, f.EndCall(t.Context(), f.ws, e.ID, nil, other), calendars.ErrForbidden)
		f.m.chats.On("LeaveEventCall", mock.Anything, target, "web", bob).Return(nil).Once()
		require.NoError(t, f.LeaveCall(t.Context(), f.ws, e.ID, nil, "web", other))
		f.m.chats.On("EndEventCall", mock.Anything, target, f.me.User, true).Return(nil).Once()
		require.NoError(t, f.EndCall(t.Context(), f.ws, e.ID, nil, f.me))
	})

	t.Run("each occurrence of a series has its own", func(t *testing.T) {
		f := newExternalFlow(t)
		e := f.withCall(t, "FREQ=DAILY;COUNT=5", now)
		second, third := now.AddDate(0, 0, 1), now.AddDate(0, 0, 2)
		_, err := f.EventCall(t.Context(), f.ws, e.ID, nil, f.me)
		require.ErrorIs(t, err, calendars.ErrInvalidOccurrence, "of which one?")
		_, err = f.EventCall(t.Context(), f.ws, e.ID, new(now.Add(time.Hour)), f.me)
		require.ErrorIs(t, err, calendars.ErrInvalidOccurrence)

		call := chats.Call{ID: types.NewIDV7Random(), Occurrence: &now}
		f.m.chats.On("EventCalls", mock.Anything, f.ws, e.ID).Return([]chats.Call{call}, nil)
		got, err := f.EventCall(t.Context(), f.ws, e.ID, &now, f.me)
		require.NoError(t, err)
		assert.Equal(t, calendars.CallOngoing, got.State)
		require.NotNil(t, got.Call)
		got, err = f.EventCall(t.Context(), f.ws, e.ID, &second, f.me)
		require.NoError(t, err)
		assert.Equal(t, calendars.CallEarly, got.State)
		assert.Nil(t, got.Call)

		// Moved on its own: open by its new time, named by either.
		moved, err := f.UpdateEvent(t.Context(), f.ws, e.ID, calendars.ScopeOne, &second, calendars.UpdateEventParams{
			Start: new(now.Add(2 * time.Minute)), End: new(now.Add(time.Hour)),
		}, f.me)
		require.NoError(t, err)
		assert.True(t, moved.CallEnabled)
		for _, id := range []types.IDV7{e.ID, moved.ID} {
			got, err = f.EventCall(t.Context(), f.ws, id, &second, f.me)
			require.NoError(t, err)
			assert.Equal(t, calendars.CallOpen, got.State)
		}

		// Skipped: none.
		require.NoError(t, f.DeleteEvent(t.Context(), f.ws, e.ID, calendars.ScopeOne, &third, f.me))
		_, err = f.EventCall(t.Context(), f.ws, e.ID, &third, f.me)
		require.ErrorIs(t, err, calendars.ErrInvalidOccurrence)

		_, err = f.UpdateEvent(t.Context(), f.ws, e.ID, calendars.ScopeOne, &now,
			calendars.UpdateEventParams{CallEnabled: new(false)}, f.me)
		require.ErrorIs(t, err, calendars.ErrOccurrenceCall)

		// Off, for the changed occurrence too.
		_, err = f.UpdateEvent(t.Context(), f.ws, e.ID, calendars.ScopeAll, nil,
			calendars.UpdateEventParams{CallEnabled: new(false)}, f.me)
		require.NoError(t, err)
		f.m.chats.AssertCalled(t, "EndEventCalls", mock.Anything, mock.Anything,
			chats.EventTarget{Workspace: f.ws, Event: e.ID}, false, f.me.User)
		_, err = f.EventCall(t.Context(), f.ws, moved.ID, nil, f.me)
		require.ErrorIs(t, err, calendars.ErrNoEventCall)
	})

	t.Run("this and the following ones take their calls along", func(t *testing.T) {
		f := newExternalFlow(t)
		e := f.withCall(t, "FREQ=DAILY;COUNT=5", now)
		second := now.AddDate(0, 0, 1)
		var to types.IDV7
		f.m.chats.On("MoveEventCalls", mock.Anything, mock.Anything, mock.MatchedBy(func(x chats.EventTarget) bool {
			return x.Event == e.ID && x.Occurrence != nil && second.Equal(*x.Occurrence)
		}), mock.Anything).Run(func(args mock.Arguments) { to, _ = args.Get(3).(types.IDV7) }).Return(nil).Once()
		following, err := f.UpdateEvent(t.Context(), f.ws, e.ID, calendars.ScopeFollowing, &second,
			calendars.UpdateEventParams{Title: new("Retro")}, f.me)
		require.NoError(t, err)
		assert.Equal(t, following.ID, to)
		assert.True(t, following.CallEnabled)
	})

	t.Run("cancelled or deleted: none", func(t *testing.T) {
		f := newExternalFlow(t)
		e := f.withCall(t, "", now)
		_, err := f.UpdateEvent(t.Context(), f.ws, e.ID, "", nil,
			calendars.UpdateEventParams{Status: new(repository.CalendarEventStatusCancelled)}, f.me)
		require.NoError(t, err)
		_, err = f.StartCall(t.Context(), f.ws, e.ID, nil, repository.ChatCallKindVideo, "web", f.me)
		require.ErrorIs(t, err, calendars.ErrNoEventCall)
		require.NoError(t, f.DeleteEvent(t.Context(), f.ws, e.ID, "", nil, f.me))
		f.m.chats.AssertNumberOfCalls(t, "EndEventCalls", 2)
		_, err = f.EventCall(t.Context(), f.ws, e.ID, nil, f.me)
		require.ErrorIs(t, err, calendars.ErrNoSuchEvent)
	})

	t.Run("not all day, unless turned off in the same change", func(t *testing.T) {
		f := newExternalFlow(t)
		day := now.Truncate(24 * time.Hour)
		allDay := calendars.EventParams{
			Title: "Off", Start: day, End: day.AddDate(0, 0, 1), AllDay: true, CallEnabled: true,
		}
		_, err := f.CreateEvent(t.Context(), f.ws, f.cal, allDay, f.me)
		require.ErrorIs(t, err, calendars.ErrAllDayCall)
		e := f.withCall(t, "", now)
		change := calendars.UpdateEventParams{AllDay: new(true), Start: &day, End: new(day.AddDate(0, 0, 1))}
		_, err = f.UpdateEvent(t.Context(), f.ws, e.ID, "", nil, change, f.me)
		require.ErrorIs(t, err, calendars.ErrAllDayCall)
		change.CallEnabled = new(false)
		e, err = f.UpdateEvent(t.Context(), f.ws, e.ID, "", nil, change, f.me)
		require.NoError(t, err)
		assert.False(t, e.CallEnabled)
	})

	t.Run("not given without chats", func(t *testing.T) {
		f := newExternalFlow(t)
		f.m.workspaceSettings.On("Bool", mock.Anything, f.ws, chats.WorkspaceEnabled).Return(false, nil)
		_, err := f.CreateEvent(t.Context(), f.ws, f.cal, calendars.EventParams{
			Title: "Review", Start: now, End: now.Add(time.Hour), CallEnabled: true,
		}, f.me)
		require.ErrorIs(t, err, calendars.ErrCallsDisabled)
		e := f.create(t, "", now)
		_, err = f.UpdateEvent(t.Context(), f.ws, e.ID, "", nil,
			calendars.UpdateEventParams{CallEnabled: new(true)}, f.me)
		require.ErrorIs(t, err, calendars.ErrCallsDisabled)
	})
}
