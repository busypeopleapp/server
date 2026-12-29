package chats_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	module "busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/resources/chats"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/viaapprest"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	chatsMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/chats"
)

func Test_Resource_HandleGetMessages(t *testing.T) {
	ws, me, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("without cursor, the latest messages", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().Messages(mock.Anything, ws, id, module.Actor{User: me}, module.MessagesParams{Limit: 20}).
			Return([]module.Message{{ID: types.NewIDV7Random(), Seq: 3, Kind: repository.ChatMessageKindText}}, nil).
			Once()
		resp, err := r.HandleGetMessages(t.Context(), chats.GetMessagesInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: id, After: -1, Limit: 20,
		})
		require.NoError(t, err)
		out, ok := resp.Response.(chats.MessagesOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		assert.Equal(t, uint64(3), out.List[0].Seq)
	})

	t.Run("the AI apps of the messages, with their current logos", func(t *testing.T) {
		app := types.NewIDV7Random()
		m := chatsMocks.NewChats(t)
		r := chats.New(m, testhelpers.GetTestApps(t, map[types.IDV7]string{app: "0123456789abcdef0123"}),
			chatsMocks.NewGuests(t), zap.NewNop())
		m.EXPECT().Messages(mock.Anything, ws, id, module.Actor{User: me}, mock.Anything).
			Return([]module.Message{
				{ID: types.NewIDV7Random(), Seq: 1, Kind: repository.ChatMessageKindText},
				{ID: types.NewIDV7Random(), Seq: 2, Kind: repository.ChatMessageKindText,
					ViaApp: &viaapp.Mark{App: &app, Name: "Claude", LogoURI: new("https://old.example.com/logo")}},
				{ID: types.NewIDV7Random(), Seq: 3, Kind: repository.ChatMessageKindText,
					ViaApp: &viaapp.Mark{Name: "Gone"}},
			}, nil).Once()
		resp, err := r.HandleGetMessages(t.Context(), chats.GetMessagesInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: id, After: -1, Limit: 20,
		})
		require.NoError(t, err)
		out, ok := resp.Response.(chats.MessagesOutput)
		require.True(t, ok)
		require.Len(t, out.List, 3)
		assert.Nil(t, out.List[0].ViaApp)
		assert.Equal(t, &viaapprest.ViaAppOutput{
			ID: &app, Name: "Claude",
			LogoURI: new(testhelpers.TestPublicURL + "/oauth/clients/" + app.String() + "/logo?v=0123456789abcdef"),
		}, out.List[1].ViaApp)
		assert.Equal(t, &viaapprest.ViaAppOutput{Name: "Gone"}, out.List[2].ViaApp)
	})

	t.Run("after 0 reads from the first message", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().
			Messages(mock.Anything, ws, id, module.Actor{User: me}, mock.MatchedBy(func(p module.MessagesParams) bool {
				return p.After != nil && *p.After == 0 && p.Before == nil && p.Around == nil
			})).
			Return(nil, nil).
			Once()
		_, err := r.HandleGetMessages(t.Context(), chats.GetMessagesInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: id,
		})
		require.NoError(t, err)
	})

	t.Run("a non-member gets not found", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().Messages(mock.Anything, ws, id, module.Actor{User: me}, mock.Anything).
			Return(nil, module.ErrNotMember).Once()
		_, err := r.HandleGetMessages(t.Context(), chats.GetMessagesInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: id, After: -1,
		})
		assert.Equal(t, resterrors.NotFound, restType(t, err))
	})
}

func Test_Resource_HandlePostMessage(t *testing.T) {
	ws, me, chat, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("posts with the client id", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().Send(mock.Anything, ws, chat, module.SendParams{ID: id, Body: "hi", Actor: module.Actor{User: me}}).
			Return(module.Message{ID: id, Seq: 4, Kind: repository.ChatMessageKindText, Body: "hi"}, nil).Once()
		resp, err := r.HandlePostMessage(t.Context(), chats.PostMessageInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, MessageID: id, Body: "hi",
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
	})

	t.Run("message errors map to REST errors", func(t *testing.T) {
		cases := []struct {
			err error
			typ resterrors.ErrorType
		}{
			{module.ErrInvalidMessageID, resterrors.InvalidRequest},
			{module.ErrMessageIDUsed, resterrors.Conflict},
			{module.ErrMessageTooLong, resterrors.InvalidRequest},
			{module.ErrInvalidThread, resterrors.InvalidRequest},
			{module.ErrReadOnly, resterrors.Conflict},
			{module.ErrBotOnlySends, resterrors.Conflict},
			{module.ErrActionsNotAllowed, resterrors.InvalidRequest},
			{&module.InvalidActionsError{Problems: []string{"actions[0]"}}, resterrors.InvalidRequest},
		}
		for _, c := range cases {
			r, m := getInstance(t)
			m.EXPECT().Send(mock.Anything, ws, chat, mock.Anything).Return(module.Message{}, c.err).Once()
			_, err := r.HandlePostMessage(t.Context(), chats.PostMessageInput{
				AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, MessageID: id, Body: "hi",
			})
			assert.Equal(t, c.typ, restType(t, err), c.err.Error())
		}
	})
}

func Test_Resource_HandleDeleteMessage(t *testing.T) {
	ws, me, chat, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	r, m := getInstance(t)
	m.EXPECT().DeleteMessage(mock.Anything, ws, chat, id, module.Actor{User: me, WorkspaceAdmin: true}).
		Return(module.ErrNoSuchMessage).Once()
	_, err := r.HandleDeleteMessage(t.Context(), chats.MessageInput{
		AuthenticatedWorkspaceUser: wsUser(t, ws, me, true), ID: chat, MessageID: id,
	})
	assert.Equal(t, resterrors.NotFound, restType(t, err))
}

func Test_Resource_HandlePostMessageAttachments(t *testing.T) {
	ws, me, chat, id, f := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random()

	t.Run("files and voice reach the domain", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().Send(mock.Anything, ws, chat, mock.MatchedBy(func(p module.SendParams) bool {
			return len(p.Files) == 1 && p.Files[0] == f && p.Voice != nil && p.Voice.DurationMs == 1500 &&
				len(p.Voice.Waveform) == 2
		})).Return(module.Message{ID: id, Kind: repository.ChatMessageKindText, Files: []module.Attachment{
			{ID: f, Name: "v.ogg", MimeType: "audio/ogg", Size: 10},
		}}, nil).Once()
		resp, err := r.HandlePostMessage(t.Context(), chats.PostMessageInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, MessageID: id,
			Files: []types.IDV7{f}, Voice: &chats.VoiceInput{DurationMs: 1500, Waveform: []int{3, 9}},
		})
		require.NoError(t, err)
		out, ok := resp.Response.(chats.MessageOutput)
		require.True(t, ok)
		require.Len(t, out.Files, 1)
		assert.Equal(t, "audio/ogg", out.Files[0].MimeType)
	})

	t.Run("attachment errors map to field errors", func(t *testing.T) {
		for _, e := range []error{module.ErrInvalidFile, module.ErrTooManyFiles, module.ErrInvalidVoice} {
			r, m := getInstance(t)
			m.EXPECT().Send(mock.Anything, ws, chat, mock.Anything).Return(module.Message{}, e).Once()
			_, err := r.HandlePostMessage(t.Context(), chats.PostMessageInput{
				AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, MessageID: id, Files: []types.IDV7{f},
			})
			assert.Equal(t, resterrors.InvalidRequest, restType(t, err), e.Error())
		}
	})
}
