package calendars_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// addMember adds someone to invite, a bot that joins calls or not.
func (f *externalFlow) addMember(t *testing.T, bot bool) types.IDV7 {
	t.Helper()
	id := types.NewIDV7Random()
	_, err := f.tx.Exec(t.Context(),
		`INSERT INTO users (id, email, instance_admin, active) VALUES ($1, $2, FALSE, TRUE)`,
		id, id.String()+"@busy.test")
	require.NoError(t, err)
	u := testhelpers.GetTestUser(t, id)
	f.m.users.On("Get", mock.Anything, id, mock.Anything).Return(u, nil).Maybe()
	f.m.users.On("Get", mock.Anything, id).Return(u, nil).Maybe()
	if bot {
		f.m.bots = append(f.m.bots, id)
	}
	return id
}

// answers are the answers of the attendees of an event.
func answers(e calendars.Event) map[types.IDV7]repository.CalendarAnswer {
	out := map[types.IDV7]repository.CalendarAnswer{}
	for _, a := range e.Attendees {
		out[a.User] = a.Answer
	}
	return out
}

func Test_Instance_BotAttendees_SQL(t *testing.T) {
	start := time.Now().UTC().Truncate(24 * time.Hour).Add(33 * time.Hour)
	everyone := func(f *externalFlow) {
		f.m.workspaces.EXPECT().ActiveMembersIn(mock.Anything, f.ws, mock.Anything).
			RunAndReturn(func(
				_ context.Context, _ types.IDV7, list []types.IDV7, _ ...pgx.Tx,
			) ([]types.IDV7, error) {
				return list, nil
			}).Maybe()
	}

	t.Run("accepts by itself, also at another time, without mail nor notification", func(t *testing.T) {
		f := newExternalFlow(t)
		everyone(f)
		bob, bot := f.addMember(t, false), f.addMember(t, true)
		e, err := f.CreateEvent(t.Context(), f.ws, f.cal, calendars.EventParams{
			Title: "Review", Start: start, End: start.Add(time.Hour), Attendees: []types.IDV7{bob, bot},
		}, f.me)
		require.NoError(t, err)
		read, err := f.Event(t.Context(), f.ws, e.ID, f.me)
		require.NoError(t, err)
		want := map[types.IDV7]repository.CalendarAnswer{
			bob: repository.CalendarAnswerNeedsAction, bot: repository.CalendarAnswerAccepted,
		}
		assert.Equal(t, want, answers(read))

		_, err = f.UpdateEvent(t.Context(), f.ws, e.ID, calendars.ScopeAll, nil, calendars.UpdateEventParams{
			Start: new(start.Add(time.Hour)), End: new(start.Add(2 * time.Hour)),
		}, f.me)
		require.NoError(t, err)
		read, err = f.Event(t.Context(), f.ws, e.ID, f.me)
		require.NoError(t, err)
		assert.Equal(t, want, answers(read))
		require.NoError(t, f.DeleteEvent(t.Context(), f.ws, e.ID, "", nil, f.me))

		mails := f.sent()
		require.NotEmpty(t, mails)
		for _, m := range mails {
			assert.Equal(t, bob, m.Recipient)
		}
		notified := 0
		for _, c := range f.m.notifications.Calls {
			if p, ok := c.Arguments.Get(2).(notifications.NotifyParams); ok {
				notified++
				assert.NotContains(t, p.Users, bot)
			}
		}
		assert.Positive(t, notified)
	})

	t.Run("one at most, beside all the people", func(t *testing.T) {
		f := newExternalFlow(t)
		everyone(f)
		bot, second := f.addMember(t, true), f.addMember(t, true)
		params := calendars.EventParams{
			Title: "Review", Start: start, End: start.Add(time.Hour), Attendees: []types.IDV7{bot, second},
		}
		_, err := f.CreateEvent(t.Context(), f.ws, f.cal, params, f.me)
		require.ErrorIs(t, err, calendars.ErrTooManyBots)

		params.Attendees = []types.IDV7{bot}
		for range calendars.MaxAttendees {
			params.Attendees = append(params.Attendees, f.addMember(t, false))
		}
		e, err := f.CreateEvent(t.Context(), f.ws, f.cal, params, f.me)
		require.NoError(t, err)
		assert.Len(t, e.Attendees, calendars.MaxAttendees+1)

		// One more person instead of the bot is one too many.
		params.Attendees[0] = f.addMember(t, false)
		_, err = f.CreateEvent(t.Context(), f.ws, f.cal, params, f.me)
		require.ErrorIs(t, err, calendars.ErrInvalidAttendees)

		_, err = f.UpdateEvent(t.Context(), f.ws, e.ID, calendars.ScopeAll, nil,
			calendars.UpdateEventParams{Attendees: &[]types.IDV7{bot, second}}, f.me)
		require.ErrorIs(t, err, calendars.ErrTooManyBots)
	})
}

func Test_Instance_CallBots_SQL(t *testing.T) {
	f := newExternalFlow(t)
	e := f.withCall(t, "", time.Now().UTC().Truncate(time.Second))
	bob, bot, presence := f.addMember(t, false), f.addMember(t, true), types.NewIDV7Random()
	target := chats.EventTarget{Workspace: f.ws, Event: e.ID}
	other := calendars.Actor{User: bob}
	params := chats.InviteBotParams{Bot: bot}
	accepted := repository.ChatCallBotAnswerAccepted

	_, err := f.InviteBot(t.Context(), f.ws, e.ID, nil, params, other)
	require.ErrorIs(t, err, calendars.ErrNotInvited)
	require.ErrorIs(t, f.RemoveBot(t.Context(), f.ws, e.ID, nil, presence, other), calendars.ErrNotInvited)
	_, err = f.CallConsents(t.Context(), f.ws, e.ID, nil, repository.LocaleFrFR, other)
	require.ErrorIs(t, err, calendars.ErrNotInvited)
	_, err = f.AnswerCallBot(t.Context(), f.ws, e.ID, nil, presence, accepted, repository.LocaleFrFR, other)
	require.ErrorIs(t, err, calendars.ErrNotInvited)

	// Who created the event is told apart from its attendees.
	_, err = f.tx.Exec(t.Context(),
		`INSERT INTO calendars_attendees (workspace, event, "user") VALUES ($1, $2, $3)`, f.ws, e.ID, bob)
	require.NoError(t, err)
	for _, c := range []struct {
		actor   calendars.Actor
		creator bool
	}{{f.me, true}, {other, false}} {
		by := chats.Actor{User: c.actor.User}
		f.m.chats.On("InviteBotToEvent", mock.Anything, target, params, by, c.creator).
			Return(chats.BotInvitation{ProjectHidden: true}, nil).Once()
		out, inviteErr := f.InviteBot(t.Context(), f.ws, e.ID, nil, params, c.actor)
		require.NoError(t, inviteErr)
		assert.True(t, out.ProjectHidden)
		f.m.chats.On("RemoveBotFromEvent", mock.Anything, target, presence, by, c.creator).Return(nil).Once()
		require.NoError(t, f.RemoveBot(t.Context(), f.ws, e.ID, nil, presence, c.actor))
	}

	reader := chats.CallReader{User: bob, Locale: repository.LocaleFrFR}
	f.m.chats.On("EventCallConsents", mock.Anything, target, reader).Return([]chats.CallConsent{{}}, nil).Once()
	list, err := f.CallConsents(t.Context(), f.ws, e.ID, nil, repository.LocaleFrFR, other)
	require.NoError(t, err)
	assert.Len(t, list, 1)
	f.m.chats.On("AnswerEventCallBot", mock.Anything, target, presence, accepted, reader).
		Return(chats.CallConsent{Answer: &accepted}, nil).Once()
	got, err := f.AnswerCallBot(t.Context(), f.ws, e.ID, nil, presence, accepted, repository.LocaleFrFR, other)
	require.NoError(t, err)
	assert.Equal(t, accepted, *got.Answer)
}
