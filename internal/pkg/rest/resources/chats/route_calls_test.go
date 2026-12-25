package chats_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	module "busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/callsrest"
	"busypeople.tech/server/internal/pkg/rest/resources/chats"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_Calls(t *testing.T) {
	ws, me, chat, call := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("starting gives the call and how to join it", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().StartCall(mock.Anything, ws, chat, repository.ChatCallKindVideo, "web", module.Actor{User: me}).
			Return(module.CallAccess{
				Call: module.Call{ID: call, Chat: chat, Kind: repository.ChatCallKindVideo, Ring: true,
					StartedAt: time.Now(), Participants: []module.CallParticipant{{User: me, Device: "web"}}},
				SFU:        &module.SFUAccess{URL: "wss://sfu.test", Token: "t", ExpiresAt: time.Now()},
				ICEServers: []module.ICEServer{{URLs: []string{"stun:stun.test"}}},
			}, nil).Once()
		resp, err := r.HandlePostCall(t.Context(), chats.PostCallInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, Kind: "video", Device: "web",
		})
		require.NoError(t, err)
		out, ok := resp.Response.(callsrest.CallAccessOutput)
		require.True(t, ok)
		assert.Equal(t, call, out.Call.ID)
		assert.Len(t, out.Call.Participants, 1)
		require.NotNil(t, out.SFU)
		assert.Len(t, out.ICEServers, 1)
	})

	t.Run("the current call, no content without one", func(t *testing.T) {
		r, m := getInstance(t)
		in := chats.GetChatInput{AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat}
		m.EXPECT().OngoingCall(mock.Anything, ws, chat, module.Actor{User: me}).
			Return(module.Call{ID: call, Chat: chat, Kind: repository.ChatCallKindAudio, StartedAt: time.Now()}, nil).
			Once()
		resp, err := r.HandleGetCurrentCall(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		out, ok := resp.Response.(callsrest.CallOutput)
		require.True(t, ok)
		assert.Equal(t, call, out.ID)

		m.EXPECT().OngoingCall(mock.Anything, ws, chat, module.Actor{User: me}).
			Return(module.Call{}, module.ErrNoSuchCall).
			Once()
		resp, err = r.HandleGetCurrentCall(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusNoContent, resp.StatusCode)
		assert.Nil(t, resp.Response)

		m.EXPECT().OngoingCall(mock.Anything, ws, chat, module.Actor{User: me}).
			Return(module.Call{}, module.ErrNotMember).
			Once()
		_, err = r.HandleGetCurrentCall(t.Context(), in)
		assert.Equal(t, resterrors.NotFound, restType(t, err))
	})

	t.Run("call errors map to REST errors", func(t *testing.T) {
		cases := []struct {
			err error
			typ resterrors.ErrorType
		}{
			{module.ErrNoSuchCall, resterrors.NotFound},
			{module.ErrCallEnded, resterrors.Conflict},
			{module.ErrCallFull, resterrors.Conflict},
			{module.ErrNoMediaServer, resterrors.NoMediaServer},
			{module.ErrInvalidDevice, resterrors.InvalidRequest},
		}
		for _, c := range cases {
			r, m := getInstance(t)
			m.EXPECT().
				JoinCall(mock.Anything, ws, chat, call, "web", mock.Anything).
				Return(module.CallAccess{}, c.err).
				Once()
			_, err := r.HandlePostJoinCall(t.Context(), chats.CallDeviceInput{
				AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, CallID: call, Device: "web",
			})
			assert.Equal(t, c.typ, restType(t, err), c.err.Error())
		}
	})
}
