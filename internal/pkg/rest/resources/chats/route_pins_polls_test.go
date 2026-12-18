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
	"busypeople.tech/server/internal/pkg/rest/resources/chats"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_Pins(t *testing.T) {
	ws, me, chat, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("pinned messages, most recent first", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().Pins(mock.Anything, ws, chat, module.Actor{User: me}).Return([]module.Pin{{
			Message:  module.Message{ID: id, Chat: chat, Kind: repository.ChatMessageKindText, Pinned: true},
			PinnedBy: &me, PinnedAt: time.Now(),
		}}, nil).Once()
		resp, err := r.HandleGetPins(
			t.Context(),
			chats.GetChatInput{AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat},
		)
		require.NoError(t, err)
		out, ok := resp.Response.(chats.PinsOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		assert.True(t, out.List[0].Message.Pinned)
	})

	t.Run("a 101st pin conflicts", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().PinMessage(mock.Anything, ws, chat, id, module.Actor{User: me}).Return(module.ErrTooManyPins).Once()
		_, err := r.HandlePutPin(t.Context(), chats.MessageInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, MessageID: id,
		})
		assert.Equal(t, resterrors.Conflict, restType(t, err))
	})
}

func Test_Resource_Polls(t *testing.T) {
	ws, me, chat, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a poll reaches the domain", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().Send(mock.Anything, ws, chat, mock.MatchedBy(func(p module.SendParams) bool {
			return p.Poll != nil && len(p.Poll.Options) == 2 && p.Poll.Anonymous && p.Poll.OpenOptions
		})).Return(module.Message{ID: id, Kind: repository.ChatMessageKindPoll, Poll: &module.Poll{
			Options: []module.PollOption{{Text: "a"}, {Text: "b"}}, Anonymous: true, OpenOptions: true,
		}}, nil).Once()
		resp, err := r.HandlePostMessage(t.Context(), chats.PostMessageInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, MessageID: id, Body: "?",
			Poll: &chats.PollInput{Options: []string{"a", "b"}, Anonymous: true, OpenOptions: true},
		})
		require.NoError(t, err)
		out, ok := resp.Response.(chats.MessageOutput)
		require.True(t, ok)
		require.NotNil(t, out.Poll)
		assert.Len(t, out.Poll.Options, 2)
		assert.True(t, out.Poll.OpenOptions)
	})

	t.Run("an added option comes back with its index", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().AddPollOption(mock.Anything, ws, chat, id, "c", module.Actor{User: me}).
			Return(module.AddedPollOption{Index: 2, Text: "c"}, nil).Once()
		resp, err := r.HandlePostPollOption(t.Context(), chats.PostPollOptionInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, MessageID: id, Text: "c",
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		assert.Equal(t, chats.PollOptionAddedOutput{Index: 2, Text: "c"}, resp.Response)
	})

	t.Run("adding options maps its errors", func(t *testing.T) {
		for err, typ := range map[error]resterrors.ErrorType{
			module.ErrFixedOptions:      resterrors.Forbidden,
			module.ErrInvalidPollOption: resterrors.InvalidRequest,
			module.ErrPollClosed:        resterrors.Conflict,
		} {
			r, m := getInstance(t)
			m.EXPECT().AddPollOption(mock.Anything, ws, chat, id, "c", module.Actor{User: me}).
				Return(module.AddedPollOption{}, err).Once()
			_, got := r.HandlePostPollOption(t.Context(), chats.PostPollOptionInput{
				AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, MessageID: id, Text: "c",
			})
			assert.Equal(t, typ, restType(t, got), err.Error())
		}
	})

	t.Run("votes on a closed poll conflict; retracting passes no option", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().
			Vote(mock.Anything, ws, chat, id, []int{1}, module.Actor{User: me}).
			Return(module.ErrPollClosed).
			Once()
		_, err := r.HandlePutVotes(t.Context(), chats.PutVotesInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, MessageID: id, Options: []int{1},
		})
		assert.Equal(t, resterrors.Conflict, restType(t, err))

		m.EXPECT().Vote(mock.Anything, ws, chat, id, []int(nil), module.Actor{User: me}).Return(nil).Once()
		_, err = r.HandleDeleteVotes(t.Context(), chats.MessageInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, MessageID: id,
		})
		require.NoError(t, err)
	})
}
