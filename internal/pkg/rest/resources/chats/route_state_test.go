package chats_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	module "busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/rest/resources/chats"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_HandlePutReaction(t *testing.T) {
	ws, me, chat, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a URL-encoded emoji is decoded", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().AddReaction(mock.Anything, ws, chat, id, "👍🏽", module.Actor{User: me}).Return(nil).Once()
		_, err := r.HandlePutReaction(t.Context(), chats.ReactionInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, MessageID: id,
			Emoji: "%F0%9F%91%8D%F0%9F%8F%BD",
		})
		require.NoError(t, err)
	})

	t.Run("reaction errors map to REST errors", func(t *testing.T) {
		cases := []struct {
			err error
			typ resterrors.ErrorType
		}{
			{module.ErrInvalidEmoji, resterrors.InvalidRequest},
			{module.ErrTooManyReactions, resterrors.Conflict},
			{module.ErrMessageDeleted, resterrors.Conflict},
		}
		for _, c := range cases {
			r, m := getInstance(t)
			m.EXPECT().AddReaction(mock.Anything, ws, chat, id, "x", mock.Anything).Return(c.err).Once()
			_, err := r.HandlePutReaction(t.Context(), chats.ReactionInput{
				AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, MessageID: id, Emoji: "x",
			})
			assert.Equal(t, c.typ, restType(t, err), c.err.Error())
		}
	})
}

func Test_Resource_HandlePostRead(t *testing.T) {
	ws, me, chat := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	r, m := getInstance(t)
	m.EXPECT().MarkRead(mock.Anything, ws, chat, int64(12), module.Actor{User: me}).Return(int64(10), nil).Once()
	resp, err := r.HandlePostRead(t.Context(), chats.PostReadInput{
		AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, Seq: 12,
	})
	require.NoError(t, err)
	assert.Equal(t, chats.ReadOutput{LastReadSeq: 10}, resp.Response)
}

func Test_Resource_HandleGetEvents(t *testing.T) {
	ws, me, chat := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("returns the page and whether more follow", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().Events(mock.Anything, ws, chat, module.Actor{User: me}, int64(3), int32(0)).
			Return([]module.Event{{Seq: 4, Type: module.EventMessageCreated, Data: []byte(`{}`)}}, true, nil).Once()
		resp, err := r.HandleGetEvents(t.Context(), chats.GetEventsInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, After: 3,
		})
		require.NoError(t, err)
		out, ok := resp.Response.(chats.EventsOutput)
		require.True(t, ok)
		assert.True(t, out.More)
		require.Len(t, out.List, 1)
		assert.Equal(t, uint64(4), out.List[0].Seq)
	})

	t.Run("beyond the sync window is gone", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().Events(mock.Anything, ws, chat, mock.Anything, int64(1), int32(0)).
			Return(nil, false, module.ErrEventsExpired).Once()
		_, err := r.HandleGetEvents(t.Context(), chats.GetEventsInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, After: 1,
		})
		assert.Equal(t, resterrors.Gone, restType(t, err))
	})
}

func Test_Resource_HandleGetSync(t *testing.T) {
	ws, me, chat := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	r, m := getInstance(t)
	m.EXPECT().Sync(mock.Anything, ws, me).
		Return([]module.SyncEntry{{Chat: chat, LastSeq: 9, LastReadSeq: 7, Unread: 2}}, nil).Once()
	resp, err := r.HandleGetSync(t.Context(), chats.GetSyncInput{AuthenticatedWorkspaceUser: wsUser(t, ws, me, false)})
	require.NoError(t, err)
	assert.Equal(
		t,
		chats.SyncOutput{List: []chats.SyncEntryOutput{{Chat: chat, LastSeq: 9, LastReadSeq: 7, Unread: 2}}},
		resp.Response,
	)
}
