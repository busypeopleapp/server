package guest_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/rest/callsrest"
	"busypeople.tech/server/internal/pkg/rest/resources/guest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_Call(t *testing.T) {
	r, m := getGuests(t)
	call := chats.Call{ID: types.NewIDV7Random(), Participants: []chats.CallParticipant{{Name: "Ada"}}}
	m.EXPECT().Call(mock.Anything, "secret", "token").
		Return(guests.Call{State: guests.CallOpen, Call: &call}, nil).Once()
	resp, err := r.HandleGetCall(t.Context(), guest.SessionInput{Link: "secret", GuestSession: "token"})
	require.NoError(t, err)
	assert.Equal(t, guest.CallOutput{State: "open", Call: new(callsrest.NewCallOutput(call))}, resp.Response)
	opens := time.Now()
	m.EXPECT().Call(mock.Anything, "secret", "token").
		Return(guests.Call{State: guests.CallEarly, OpensAt: &opens}, nil).Once()
	resp, err = r.HandleGetCall(t.Context(), guest.SessionInput{Link: "secret", GuestSession: "token"})
	require.NoError(t, err)
	assert.Equal(t, guest.CallOutput{State: "early", OpensAt: &opens}, resp.Response)

	in := guest.CallDeviceInput{Link: "secret", GuestSession: "token", Device: "web"}
	m.EXPECT().JoinCall(mock.Anything, "secret", "token", "web").Return(chats.CallAccess{Call: call}, nil).Once()
	resp, err = r.HandlePostJoinCall(t.Context(), in)
	require.NoError(t, err)
	assert.Equal(t, callsrest.CallAccessOutput{Call: callsrest.NewCallOutput(call)}, resp.Response)

	m.EXPECT().LeaveCall(mock.Anything, "secret", "token", "web").Return(nil).Once()
	_, err = r.HandlePostLeaveCall(t.Context(), in)
	require.NoError(t, err)

	for cause, want := range map[error]resterrors.ErrorType{
		guests.ErrCallEnded:                       resterrors.GuestCallEnded,
		chats.ErrCallEnded:                        resterrors.GuestCallEnded,
		chats.ErrNobodyInCall:                     resterrors.GuestCallWaiting,
		chats.ErrCallFull:                         resterrors.GuestCallFull,
		chats.ErrNoMediaServer:                    resterrors.NoMediaServer,
		chats.ErrInvalidDevice:                    resterrors.InvalidRequest,
		guests.ErrCannotJoinCall:                  resterrors.GuestLinkUnavailable,
		&guests.CallNotOpenError{OpensAt: &opens}: resterrors.EventCallNotOpen,
	} {
		m.EXPECT().JoinCall(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(chats.CallAccess{}, cause).Once()
		_, err = r.HandlePostJoinCall(t.Context(), in)
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, want, restErr.Type, cause.Error())
	}
}
