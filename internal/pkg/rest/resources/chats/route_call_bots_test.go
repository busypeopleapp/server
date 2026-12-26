package chats_test

import (
	"net/http"
	"testing"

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

func Test_Resource_CallBots(t *testing.T) {
	ws, me, chat, call := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	bot, project := types.NewIDV7Random(), types.NewIDV7Random()
	r, m := getInstance(t)
	user := wsUser(t, ws, me, false)

	params := module.InviteBotParams{Bot: bot, Project: &project}
	m.EXPECT().InviteBot(mock.Anything, ws, chat, call, params, module.Actor{User: me}).
		Return(module.BotInvitation{Bot: module.CallBot{User: bot}, ProjectHidden: true}, nil).Once()
	invite := chats.PostCallBotInput{
		AuthenticatedWorkspaceUser: user, ID: chat, CallID: call, Bot: bot, Project: &project,
	}
	resp, err := r.HandlePostCallBot(t.Context(), invite)
	require.NoError(t, err)
	assert.Equal(t, http.StatusCreated, resp.StatusCode)
	invited, ok := resp.Response.(callsrest.BotInvitationOutput)
	require.True(t, ok)
	assert.Equal(t, bot, invited.Bot.User)
	assert.True(t, invited.ProjectHidden)

	for cause, want := range map[error]resterrors.ErrorType{
		module.ErrNotBotManager: resterrors.NotAllowedToManageBot,
		module.ErrCallEnded:     resterrors.Conflict,
		module.ErrNoSuchCall:    resterrors.NotFound,
		module.ErrNoMediaServer: resterrors.NoMediaServer,
	} {
		m.EXPECT().InviteBot(mock.Anything, ws, chat, call, params, mock.Anything).
			Return(module.BotInvitation{}, cause).Once()
		_, err = r.HandlePostCallBot(t.Context(), invite)
		assert.Equal(t, want, restType(t, err), cause.Error())
	}

	remove := chats.CallBotInput{AuthenticatedWorkspaceUser: user, ID: chat, CallID: call, Bot: bot}
	m.EXPECT().RemoveBot(mock.Anything, ws, chat, call, bot, module.Actor{User: me}).Return(nil).Once()
	_, err = r.HandleDeleteCallBot(t.Context(), remove)
	require.NoError(t, err)
	m.EXPECT().RemoveBot(mock.Anything, ws, chat, call, bot, mock.Anything).Return(module.ErrNoSuchBot).Once()
	_, err = r.HandleDeleteCallBot(t.Context(), remove)
	assert.Equal(t, resterrors.NotFound, restType(t, err))
}

func Test_Resource_CallConsent(t *testing.T) {
	ws, me, chat, call := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	bot, accepted := types.NewIDV7Random(), repository.ChatCallBotAnswerAccepted
	r, m := getInstance(t)
	user := wsUser(t, ws, me, false)
	mine := mock.MatchedBy(func(c module.CallReader) bool { return c.User == me && !c.Guest })

	read := chats.CallInput{AuthenticatedWorkspaceUser: user, ID: chat, CallID: call}
	m.EXPECT().CallConsents(mock.Anything, ws, chat, call, mine).Return([]module.CallConsent{{Bot: bot}}, nil).Once()
	resp, err := r.HandleGetCallConsent(t.Context(), read)
	require.NoError(t, err)
	list, ok := resp.Response.(callsrest.ConsentsOutput)
	require.True(t, ok)
	require.Len(t, list.List, 1)
	assert.Nil(t, list.List[0].Answer)
	m.EXPECT().CallConsents(mock.Anything, ws, chat, call, mine).Return(nil, module.ErrNotInCall).Once()
	_, err = r.HandleGetCallConsent(t.Context(), read)
	assert.Equal(t, resterrors.ConsentNotInCall, restType(t, err))

	answer := chats.PutCallConsentInput{
		AuthenticatedWorkspaceUser: user, ID: chat, CallID: call, Bot: bot, Answer: "accepted",
	}
	m.EXPECT().AnswerCallBot(mock.Anything, ws, chat, call, bot, accepted, mine).
		Return(module.CallConsent{Bot: bot, Answer: &accepted}, nil).Once()
	resp, err = r.HandlePutCallConsent(t.Context(), answer)
	require.NoError(t, err)
	out, ok := resp.Response.(callsrest.ConsentOutput)
	require.True(t, ok)
	assert.Equal(t, new("accepted"), out.Answer)
	m.EXPECT().AnswerCallBot(mock.Anything, ws, chat, call, bot, accepted, mine).
		Return(module.CallConsent{}, module.ErrBotGone).Once()
	_, err = r.HandlePutCallConsent(t.Context(), answer)
	assert.Equal(t, resterrors.ConsentBotGone, restType(t, err))
	m.EXPECT().AnswerCallBot(mock.Anything, ws, chat, call, bot, accepted, mine).
		Return(module.CallConsent{}, module.ErrNoSuchCall).Once()
	_, err = r.HandlePutCallConsent(t.Context(), answer)
	assert.Equal(t, resterrors.NotFound, restType(t, err))
}
