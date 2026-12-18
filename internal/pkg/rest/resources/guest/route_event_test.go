package guest_test

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	module "busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/resources/guest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	guestMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/guest"
)

func getInstance(t testing.TB) (*guest.Resources, *guestMocks.Calendars) {
	t.Helper()
	m := guestMocks.NewCalendars(t)
	return guest.New(m, guestMocks.NewGuests(t), zap.NewNop()), m
}

func Test_Resource_Event(t *testing.T) {
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	linked := module.LinkedEvent{
		State: module.LinkActive, Title: "Review", Workspace: "Acme", Organizer: "Ann",
		Attendee: module.ExternalAttendee{Email: "john@example.com", Answer: repository.CalendarAnswerNeedsAction},
		Event: &module.Event{
			Title: "Review", Description: "Internal notes", Location: "Room 4", Start: start, End: start.Add(time.Hour),
			Revision: 3, Attendees: []module.Attendee{{}},
		},
	}

	t.Run("read", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().EventByLink(mock.Anything, "secret").Return(linked, nil).Once()
		resp, err := r.HandleGetEvent(t.Context(), guest.LinkInput{Link: "secret"})
		require.NoError(t, err)
		assert.Equal(t, guest.EventOutput{
			State: "active", Title: "Review", Workspace: "Acme", Organizer: "Ann", Start: &start,
			End: new(start.Add(time.Hour)), Location: "Room 4", Revision: 3, Email: "john@example.com",
			Answer: "needs_action",
		}, resp.Response)
	})

	t.Run("a deleted event has no times", func(t *testing.T) {
		r, m := getInstance(t)
		gone := linked
		gone.State, gone.Event = module.LinkCancelled, nil
		m.EXPECT().EventByLink(mock.Anything, "secret").Return(gone, nil).Once()
		resp, err := r.HandleGetEvent(t.Context(), guest.LinkInput{Link: "secret"})
		require.NoError(t, err)
		out, ok := resp.Response.(guest.EventOutput)
		require.True(t, ok)
		assert.Equal(t, "cancelled", out.State)
		assert.Equal(t, "Review", out.Title)
		assert.Nil(t, out.Start)
	})

	t.Run("answered", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().AnswerByLink(mock.Anything, "secret", repository.CalendarAnswerAccepted, "See you", int32(3)).
			Return(linked, nil).Once()
		_, err := r.HandlePutEventAnswer(t.Context(), guest.PutEventAnswerInput{
			Link: "secret", Answer: "accepted", Comment: "See you", Revision: new(uint32(3)),
		})
		require.NoError(t, err)
	})

	t.Run("errors map to REST errors", func(t *testing.T) {
		for err, want := range map[error]resterrors.ErrorType{
			module.ErrNoSuchLink:      resterrors.GuestLinkInvalid,
			module.ErrLinkUnavailable: resterrors.GuestLinkUnavailable,
			module.ErrEventChanged:    resterrors.EventChanged,
			module.ErrNotAnswerable:   resterrors.EventClosed,
			module.ErrInvalidAnswer:   resterrors.InvalidRequest,
		} {
			r, m := getInstance(t)
			m.EXPECT().AnswerByLink(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(module.LinkedEvent{}, err).Once()
			_, got := r.HandlePutEventAnswer(t.Context(), guest.PutEventAnswerInput{Revision: new(uint32(3))})
			restErr, ok := errors.AsType[*resterrors.Error](got)
			require.True(t, ok, err.Error())
			assert.Equal(t, want, restErr.Type, err.Error())
		}

		r, _ := getInstance(t)
		_, got := r.HandlePutEventAnswer(t.Context(), guest.PutEventAnswerInput{Revision: new(uint32(math.MaxUint32))})
		restErr, ok := errors.AsType[*resterrors.Error](got)
		require.True(t, ok)
		assert.Equal(t, resterrors.EventChanged, restErr.Type)
	})
}
