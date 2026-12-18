package calendars_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_InviteByEmail_Refused(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	create := func(t *testing.T, i *calendars.Instance, m *mocks, emails ...string) error {
		t.Helper()
		enabled(m, ws, true)
		var list []calendars.ExternalInvite
		for _, e := range emails {
			list = append(list, calendars.ExternalInvite{Email: e})
		}
		_, err := i.CreateEvent(t.Context(), ws, types.NewIDV7Random(), calendars.EventParams{
			Title: "Review", Start: start, End: start.Add(time.Hour), External: list,
		}, calendars.Actor{User: me})
		return err
	}

	t.Run("malformed addresses, each named", func(t *testing.T) {
		i, m := getInstance(t)
		var bad *guests.AddressesError
		require.ErrorAs(t, create(t, i, m, "ann@example.com", "bob", "cleo@"), &bad)
		assert.Equal(t, []string{"bob", "cleo@"}, bad.Addresses)
	})

	t.Run("addresses of members, each named", func(t *testing.T) {
		i, m := getInstance(t)
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.workspaces.On("ActiveMembersByEmail", mock.Anything, ws, []string{"ann@example.com", "bob@example.com"}).
			Return(map[string]types.IDV7{"bob@example.com": types.NewIDV7Random()}, nil).Once()
		var members *guests.MembersError
		require.ErrorAs(t, create(t, i, m, "ann@example.com", "Bob@example.com"), &members)
		assert.Equal(t, []string{"bob@example.com"}, members.Addresses)
	})

	t.Run("without mailing", func(t *testing.T) {
		i, m := getInstance(t)
		m.mailing.On("Enabled", mock.Anything).Return(false).Once()
		require.ErrorIs(t, create(t, i, m, "ann@example.com"), guests.ErrNoMailing)
	})

	t.Run("more than 100", func(t *testing.T) {
		i, m := getInstance(t)
		list := make([]string, 0, calendars.MaxAttendees+1)
		for n := range calendars.MaxAttendees + 1 {
			list = append(list, strings.Repeat("a", n+1)+"@e.co")
		}
		list[100] = "last@e.co"
		require.ErrorIs(t, create(t, i, m, list...), calendars.ErrInvalidAttendees)
	})

	t.Run("no answer is not an answer", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.AnswerByLink(t.Context(), "x", repository.CalendarAnswerNeedsAction, "", 0)
		require.ErrorIs(t, err, calendars.ErrInvalidAnswer)
	})
}
