package calendars_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	module "busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/callsrest"
	"busypeople.tech/server/internal/pkg/rest/resources/calendars"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_EventCalls(t *testing.T) {
	ws, me, id, callID := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	actor := module.Actor{User: me}
	access := chats.CallAccess{Call: chats.Call{ID: callID, Event: &id, Occurrence: &at}}

	t.Run("read", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().EventCall(mock.Anything, ws, id, &at, actor).
			Return(module.EventCall{State: module.CallOngoing, OpensAt: at, ClosesAt: at, Call: &access.Call}, nil).
			Once()
		in := calendars.EventCallInput{AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: id, Occurrence: &at}
		resp, err := r.HandleGetEventCall(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(calendars.EventCallOutput)
		require.True(t, ok)
		assert.Equal(t, "ongoing", out.State)
		require.NotNil(t, out.Call)
		assert.Equal(t, &id, out.Call.Event)

		m.EXPECT().EventCall(mock.Anything, ws, id, &at, actor).
			Return(module.EventCall{State: module.CallEarly}, nil).Once()
		resp, err = r.HandleGetEventCall(t.Context(), in)
		require.NoError(t, err)
		out, _ = resp.Response.(calendars.EventCallOutput)
		assert.Nil(t, out.Call)
	})

	t.Run("started with video by default, joined, left, ended", func(t *testing.T) {
		r, m := getInstance(t)
		user := wsUser(t, ws, me, false)
		m.EXPECT().StartCall(mock.Anything, ws, id, &at, repository.ChatCallKindVideo, "web", actor).
			Return(access, nil).Once()
		resp, err := r.HandlePostEventCall(t.Context(), calendars.PostEventCallInput{
			AuthenticatedWorkspaceUser: user, ID: id, Occurrence: &at, Device: "web",
		})
		require.NoError(t, err)
		out, ok := resp.Response.(callsrest.CallAccessOutput)
		require.True(t, ok)
		assert.Equal(t, callID, out.Call.ID)

		device := calendars.EventCallDeviceInput{
			AuthenticatedWorkspaceUser: user, ID: id, Occurrence: &at, Device: "web",
		}
		m.EXPECT().JoinCall(mock.Anything, ws, id, &at, "web", actor).Return(access, nil).Once()
		_, err = r.HandlePostJoinEventCall(t.Context(), device)
		require.NoError(t, err)
		m.EXPECT().LeaveCall(mock.Anything, ws, id, &at, "web", actor).Return(nil).Once()
		_, err = r.HandlePostLeaveEventCall(t.Context(), device)
		require.NoError(t, err)
		m.EXPECT().EndCall(mock.Anything, ws, id, &at, actor).Return(nil).Once()
		_, err = r.HandlePostEndEventCall(t.Context(), calendars.EventCallInput{
			AuthenticatedWorkspaceUser: user, ID: id, Occurrence: &at,
		})
		require.NoError(t, err)
	})

	t.Run("errors", func(t *testing.T) {
		for _, c := range []struct {
			err error
			typ resterrors.ErrorType
		}{
			{&module.CallNotOpenError{OpensAt: at}, resterrors.EventCallNotOpen},
			{module.ErrCallOver, resterrors.EventCallOver},
			{module.ErrNoEventCall, resterrors.NotFound},
			{module.ErrNotInvited, resterrors.Forbidden},
			{module.ErrAllDayCall, resterrors.InvalidRequest},
			{module.ErrOccurrenceCall, resterrors.InvalidRequest},
			{module.ErrCallsDisabled, resterrors.InvalidRequest},
			{chats.ErrNoSuchCall, resterrors.NotFound},
			{chats.ErrDisabled, resterrors.Forbidden},
			{chats.ErrCallQuota, resterrors.PlanQuota},
			{chats.ErrCallFull, resterrors.Conflict},
			{chats.ErrNoMediaServer, resterrors.NoMediaServer},
		} {
			r, m := getInstance(t)
			m.EXPECT().JoinCall(mock.Anything, ws, id, (*time.Time)(nil), "web", actor).
				Return(chats.CallAccess{}, c.err).Once()
			_, err := r.HandlePostJoinEventCall(t.Context(), calendars.EventCallDeviceInput{
				AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: id, Device: "web",
			})
			assert.Equal(t, c.typ, restType(t, err), c.err.Error())
			if c.typ == resterrors.EventCallNotOpen {
				restErr, _ := errors.AsType[*resterrors.Error](err)
				require.NotNil(t, restErr.Data)
				assert.Equal(t, &at, restErr.Data.OpensAt)
			}
		}
	})
}
