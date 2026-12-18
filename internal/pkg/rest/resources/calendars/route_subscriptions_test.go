package calendars_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	module "busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/resources/calendars"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_Subscriptions(t *testing.T) {
	ws, me, room := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("the shared calendars, a page of them, with subscriptions", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().SharedCalendars(mock.Anything, ws, "room", mock.Anything, mock.Anything, module.Actor{User: me}).
			Return([]module.Calendar{{ID: room, Kind: repository.CalendarKindShared, Name: "Room A",
				Description: "12 seats", Subscribed: true, Access: module.AccessFull}}, int64(1), nil).Once()
		in := calendars.SharedCalendarsInput{AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), Search: "room"}
		resp, err := r.HandleGetSharedCalendars(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(calendars.CalendarsOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		assert.True(t, out.List[0].Subscribed)
		assert.Equal(t, "12 seats", out.List[0].Description)
	})

	t.Run("subscribing and unsubscribing", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().Subscribe(mock.Anything, ws, room, module.Actor{User: me}).
			Return(module.Calendar{ID: room, Subscribed: true}, nil).Once()
		resp, err := r.HandlePutSubscription(t.Context(), calendars.CalendarInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: room,
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		m.EXPECT().RemovePrefs(mock.Anything, ws, room, module.Actor{User: me}).Return(nil).Once()
		_, err = r.HandleDeleteSubscription(t.Context(), calendars.CalendarInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: room,
		})
		require.NoError(t, err)

		m.EXPECT().Subscribe(mock.Anything, ws, room, mock.Anything).
			Return(module.Calendar{}, module.ErrNoSuchCalendar).Once()
		_, err = r.HandlePutSubscription(t.Context(), calendars.CalendarInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: room,
		})
		assert.Equal(t, resterrors.NotFound, restType(t, err))
	})
}
