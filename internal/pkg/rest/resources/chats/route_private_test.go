package chats_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	module "busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/rest/resources/chats"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_Private(t *testing.T) {
	ws, me, chat := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	device, bobDevice := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a commit returns the new epoch", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().PostCommit(mock.Anything, ws, chat, module.CommitParams{
			Device: device, Generation: 1, Epoch: 2, Commit: []byte("c"), Actor: module.Actor{User: me},
			Welcomes: []module.WelcomeParams{{Device: bobDevice, Welcome: []byte("w")}},
		}).Return(int64(3), nil).Once()
		resp, err := r.HandlePostCommit(t.Context(), chats.PostCommitInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, Device: device, Generation: new(int64(1)),
			Epoch: 2, Commit: []byte("c"), Welcomes: []chats.WelcomeInput{{Device: bobDevice, Welcome: []byte("w")}},
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		assert.Equal(t, chats.EpochOutput{Generation: 1, Epoch: 3}, resp.Response)
	})

	t.Run("an edit with ciphertext edits the encrypted message", func(t *testing.T) {
		r, m := getInstance(t)
		id := types.NewIDV7Random()
		m.EXPECT().EditEncrypted(mock.Anything, ws, chat, id, module.EncryptedEdit{
			Ciphertext: []byte("new"), Epoch: 4, Generation: new(int64(1)),
		}, module.Actor{User: me}).
			Return(module.Message{ID: id, Ciphertext: []byte("new"), Epoch: new(int64(4)), Generation: new(int64(1))}, nil).
			Once()
		resp, err := r.HandlePatchMessage(t.Context(), chats.PatchMessageInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, MessageID: id,
			Ciphertext: []byte("new"), Epoch: 4, Generation: new(int64(1)),
		})
		require.NoError(t, err)
		out, ok := resp.Response.(chats.MessageOutput)
		require.True(t, ok)
		assert.Equal(t, []byte("new"), out.Ciphertext)
		assert.Equal(t, new(uint64(1)), out.Generation)
	})

	t.Run("a direct chat is private", func(t *testing.T) {
		r, m := getInstance(t)
		other := types.NewIDV7Random()
		m.EXPECT().OpenDirect(mock.Anything, ws, module.Actor{User: me}, other).
			Return(module.ChatWithMember{ID: chat, MLSEpoch: new(int64(0)), MLSGeneration: new(int64(0))}, nil).Once()
		resp, err := r.HandlePostDirect(t.Context(), chats.PostDirectInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), User: other,
		})
		require.NoError(t, err)
		out, ok := resp.Response.(chats.ChatOutput)
		require.True(t, ok)
		assert.Equal(t, new(uint64(0)), out.MLSEpoch)
		assert.Equal(t, new(uint64(0)), out.MLSGeneration)
	})

	t.Run("private chat errors map to REST errors", func(t *testing.T) {
		cases := []struct {
			err error
			typ resterrors.ErrorType
		}{
			{module.ErrEpochConflict, resterrors.Conflict},
			{module.ErrGenerationConflict, resterrors.Conflict},
			{module.ErrNotPrivate, resterrors.InvalidRequest},
			{module.ErrEncryptedOnly, resterrors.InvalidRequest},
			{module.ErrInvalidMLSMessage, resterrors.InvalidRequest},
			{module.ErrInvalidMLSDevice, resterrors.InvalidRequest},
			{module.ErrPrivateUnavailable, resterrors.Forbidden},
			{module.ErrNotMember, resterrors.NotFound},
		}
		for _, c := range cases {
			r, m := getInstance(t)
			m.EXPECT().PostCommit(mock.Anything, ws, chat, mock.Anything).Return(0, c.err).Once()
			_, err := r.HandlePostCommit(t.Context(), chats.PostCommitInput{
				AuthenticatedWorkspaceUser: wsUser(
					t,
					ws,
					me,
					false,
				),
				ID:         chat,
				Device:     device,
				Generation: new(int64(0)),
				Commit:     []byte("c"),
			})
			assert.Equal(t, c.typ, restType(t, err), c.err.Error())
		}
	})

	t.Run("an unknown welcome is not found", func(t *testing.T) {
		r, m := getInstance(t)
		id := types.NewIDV7Random()
		m.EXPECT().AckWelcome(mock.Anything, ws, device, id, module.Actor{User: me}).
			Return(module.ErrNoSuchWelcome).Once()
		_, err := r.HandleDeleteWelcome(t.Context(), chats.DeleteWelcomeInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), WelcomeID: id, Device: device,
		})
		assert.Equal(t, resterrors.NotFound, restType(t, err))
	})
}

func Test_Resource_DirectPeer(t *testing.T) {
	ws, me, other, chat := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a member reads the other as peer", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().Get(mock.Anything, ws, chat, module.Actor{User: me}).
			Return(module.ChatWithMember{ID: chat, Kind: "direct", Peer: &other}, nil).Once()
		resp, err := r.HandleGetChat(t.Context(), chats.GetChatInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat,
		})
		require.NoError(t, err)
		out, ok := resp.Response.(chats.ChatOutput)
		require.True(t, ok)
		assert.Equal(t, &other, out.Peer)
		assert.Empty(t, out.Members)
	})

	t.Run("a workspace admin outside the chat reads both members", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().Get(mock.Anything, ws, chat, module.Actor{User: me, WorkspaceAdmin: true}).
			Return(module.ChatWithMember{ID: chat, Kind: "direct", Members: []types.IDV7{other, chat}}, nil).Once()
		resp, err := r.HandleGetChat(t.Context(), chats.GetChatInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, true), ID: chat,
		})
		require.NoError(t, err)
		out, ok := resp.Response.(chats.ChatOutput)
		require.True(t, ok)
		assert.Nil(t, out.Peer)
		assert.Len(t, out.Members, 2)
	})
}
