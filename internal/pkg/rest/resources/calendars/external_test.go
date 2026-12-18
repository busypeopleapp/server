package calendars_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	module "busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest/resources/calendars"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_ExternalAttendees(t *testing.T) {
	ws, me, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	post := func(t *testing.T) calendars.PostEventInput {
		t.Helper()
		return calendars.PostEventInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: id, Title: "Review", Start: &start,
			End: new(start.Add(time.Hour)), ExternalAttendees: []calendars.ExternalAttendeeInput{{Email: "a@e.co"}},
		}
	}

	t.Run("invited, and given back", func(t *testing.T) {
		r, m := getInstance(t)
		john := types.NewIDV7Random()
		m.EXPECT().CreateEvent(mock.Anything, ws, id, mock.MatchedBy(func(p module.EventParams) bool {
			return assert.ObjectsAreEqual([]module.ExternalInvite{{Email: "a@e.co"}}, p.External)
		}), mock.Anything).Return(module.Event{External: []module.ExternalAttendee{
			{ID: john, Email: "a@e.co", Answer: repository.CalendarAnswerNeedsAction},
		}}, nil).Once()
		resp, err := r.HandlePostEvent(t.Context(), post(t))
		require.NoError(t, err)
		out, ok := resp.Response.(calendars.EventOutput)
		require.True(t, ok)
		assert.Equal(t, []calendars.ExternalAttendeeOutput{{ID: john, Email: "a@e.co", Answer: "needs_action"}},
			out.ExternalAttendees)
	})

	t.Run("who joins the call", func(t *testing.T) {
		r, m := getInstance(t)
		in := post(t)
		in.CallEnabled = true
		in.ExternalAttendees = []calendars.ExternalAttendeeInput{
			{Email: "a@e.co", CanJoinCall: new(true)},
			{Email: "b@e.co"},
		}
		m.EXPECT().CreateEvent(mock.Anything, ws, id, mock.MatchedBy(func(p module.EventParams) bool {
			return p.CallEnabled && assert.ObjectsAreEqual([]module.ExternalInvite{
				{Email: "a@e.co", CanJoinCall: new(true)}, {Email: "b@e.co"},
			}, p.External)
		}), mock.Anything).Return(module.Event{CallEnabled: true, External: []module.ExternalAttendee{
			{ID: types.NewIDV7Random(), CanJoinCall: new(true)}, {ID: types.NewIDV7Random()},
		}}, nil).Once()
		resp, err := r.HandlePostEvent(t.Context(), in)
		require.NoError(t, err)
		out, _ := resp.Response.(calendars.EventOutput)
		require.Len(t, out.ExternalAttendees, 2)
		assert.True(t, out.ExternalAttendees[0].JoinsCall)
		assert.False(t, out.ExternalAttendees[1].JoinsCall)
		assert.Nil(t, out.ExternalAttendees[1].CanJoinCall)
	})

	t.Run("a list left out of a change changes nothing, an empty one clears it", func(t *testing.T) {
		for _, list := range []*[]calendars.ExternalAttendeeInput{nil, {}} {
			r, m := getInstance(t)
			m.EXPECT().UpdateEvent(mock.Anything, ws, id, mock.Anything, mock.Anything,
				mock.MatchedBy(func(p module.UpdateEventParams) bool { return (p.External == nil) == (list == nil) }),
				mock.Anything).Return(module.Event{}, nil).Once()
			_, err := r.HandlePatchEvent(t.Context(), calendars.PatchEventInput{
				AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: id, ExternalAttendees: list,
			})
			require.NoError(t, err)
		}
	})

	t.Run("not by an integration", func(t *testing.T) {
		r, _ := getInstance(t)
		ctx := integrations.WithAccess(t.Context(), integrations.Access{})
		_, err := r.HandlePostEvent(ctx, post(t))
		assert.Equal(t, resterrors.IntegrationScope, restType(t, err))
		_, err = r.HandlePatchEvent(ctx, calendars.PatchEventInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: id,
			ExternalAttendees: &[]calendars.ExternalAttendeeInput{},
		})
		assert.Equal(t, resterrors.IntegrationScope, restType(t, err))
	})

	t.Run("errors map to REST errors", func(t *testing.T) {
		for _, c := range []struct {
			err    error
			typ    resterrors.ErrorType
			fields int
		}{
			{guests.ErrNoMailing, resterrors.NoMailing, 0},
			{guests.ErrTooManyCallGuests, resterrors.InvalidRequest, 1},
			{&guests.LimitError{Limit: 1}, resterrors.GuestLimitMember, 0},
			{&guests.LimitError{Workspace: true, Limit: 1}, resterrors.GuestLimitWorkspace, 0},
			{&guests.AddressesError{Addresses: []string{"a", "b"}}, resterrors.InvalidRequest, 2},
			{&guests.MembersError{Addresses: []string{"a@e.co", "b@e.co"}}, resterrors.InvalidRequest, 2},
		} {
			r, m := getInstance(t)
			m.EXPECT().CreateEvent(mock.Anything, ws, id, mock.Anything, mock.Anything).
				Return(module.Event{}, c.err).Once()
			_, err := r.HandlePostEvent(t.Context(), post(t))
			assert.Equal(t, c.typ, restType(t, err), c.err.Error())
			restErr, _ := errors.AsType[*resterrors.Error](err)
			var said []string
			for _, f := range restErr.Fields {
				said = append(said, f...)
			}
			assert.Len(t, said, c.fields)
		}
	})
}

func Test_PatchEvent_IntegrationLettingIn(t *testing.T) {
	event := types.NewIDV7Random()
	external := []module.ExternalAttendee{{ID: types.NewIDV7Random()}}
	ctx := integrations.WithAccess(t.Context(), integrations.Access{})
	for name, c := range map[string]struct {
		before  module.Event
		refused bool
	}{
		"people invited by email": {module.Event{External: external}, true},
		"none":                    {module.Event{}, false},
		"a call already":          {module.Event{External: external, CallEnabled: true}, false},
	} {
		t.Run(name, func(t *testing.T) {
			r, m := getInstance(t)
			m.EXPECT().Event(mock.Anything, mock.Anything, event, mock.Anything).Return(c.before, nil).Once()
			if !c.refused {
				m.EXPECT().UpdateEvent(mock.Anything, mock.Anything, event, mock.Anything, mock.Anything, mock.Anything,
					mock.Anything).Return(module.Event{}, nil).Once()
			}
			in := calendars.PatchEventInput{
				AuthenticatedWorkspaceUser: wsUser(t, types.NewIDV7Random(), types.NewIDV7Random(), false),
				ID:                         event, CallEnabled: new(true),
			}
			_, err := r.HandlePatchEvent(ctx, in)
			assert.Equal(t, c.refused, err != nil)
		})
	}
}
