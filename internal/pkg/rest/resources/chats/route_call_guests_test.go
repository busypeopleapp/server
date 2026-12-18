package chats_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	module "busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/rest/resources/chats"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_CallGuests(t *testing.T) {
	ws, me, chat, call := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	actor := module.Actor{User: me}
	invitation := guests.Invitation{ID: types.NewIDV7Random(), Email: "ann@example.com", Call: &call}
	emails := []string{"ann@example.com"}

	r, _, g := getInstanceWithGuests(t)
	g.EXPECT().InviteToCall(mock.Anything, ws, chat, call, actor, emails).
		Return([]guests.Invitation{invitation}, nil).Once()
	resp, err := r.HandlePostCallGuests(t.Context(), chats.PostCallGuestsInput{
		AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, CallID: call, Emails: emails,
	})
	require.NoError(t, err)
	assert.Equal(t, http.StatusCreated, resp.StatusCode)

	g.EXPECT().CallInvitations(mock.Anything, ws, chat, call, actor).
		Return([]guests.Invitation{invitation}, nil).Once()
	resp, err = r.HandleGetCallGuests(t.Context(), chats.CallInput{
		AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, CallID: call,
	})
	require.NoError(t, err)
	out, ok := resp.Response.(chats.CallGuestsOutput)
	require.True(t, ok)
	require.Len(t, out.List, 1)
	assert.Equal(t, "ann@example.com", out.List[0].Email)

	g.EXPECT().RevokeCallInvitation(mock.Anything, ws, chat, call, actor, invitation.ID).Return(nil).Once()
	_, err = r.HandleDeleteCallGuest(t.Context(), chats.CallGuestInput{
		AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, CallID: call, Invitation: invitation.ID,
	})
	require.NoError(t, err)

	for cause, want := range map[error]resterrors.ErrorType{
		guests.ErrTooManyCallGuests: resterrors.InvalidRequest,
		guests.ErrUnavailable:       resterrors.GuestAccessDisabled,
		guests.ErrNoSuchInvitation:  resterrors.NotFound,
		module.ErrNotCallStarter:    resterrors.Forbidden,
		module.ErrNotPublicChannel:  resterrors.Forbidden,
		module.ErrCallEnded:         resterrors.Conflict,
	} {
		g.EXPECT().InviteToCall(mock.Anything, ws, chat, call, actor, emails).Return(nil, cause).Once()
		_, err = r.HandlePostCallGuests(t.Context(), chats.PostCallGuestsInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, CallID: call, Emails: emails,
		})
		assert.Equal(t, want, restType(t, err), cause.Error())
	}
}
