package calendars_test

import (
	"net/http"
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

func Test_Resource_EventCallBots(t *testing.T) {
	ws, me, id, bot := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	at, accepted := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), repository.ChatCallBotAnswerAccepted
	actor := module.Actor{User: me}
	r, m := getInstance(t)
	user := wsUser(t, ws, me, false)

	invite := calendars.PostEventCallBotInput{AuthenticatedWorkspaceUser: user, ID: id, Occurrence: &at, Bot: bot}
	m.EXPECT().InviteBot(mock.Anything, ws, id, &at, chats.InviteBotParams{Bot: bot}, actor).
		Return(chats.BotInvitation{Bot: chats.CallBot{User: bot}}, nil).Once()
	resp, err := r.HandlePostEventCallBot(t.Context(), invite)
	require.NoError(t, err)
	assert.Equal(t, http.StatusCreated, resp.StatusCode)
	invited, ok := resp.Response.(callsrest.BotInvitationOutput)
	require.True(t, ok)
	assert.Equal(t, bot, invited.Bot.User)
	for cause, want := range map[error]resterrors.ErrorType{
		chats.ErrNotBotManager:    resterrors.NotAllowedToManageBot,
		module.ErrNotInvited:      resterrors.Forbidden,
		chats.ErrNoSuchCall:       resterrors.NotFound,
		chats.ErrBotAlreadyInCall: resterrors.BotAlreadyInCall,
	} {
		m.EXPECT().InviteBot(mock.Anything, ws, id, &at, mock.Anything, actor).
			Return(chats.BotInvitation{}, cause).Once()
		_, err = r.HandlePostEventCallBot(t.Context(), invite)
		assert.Equal(t, want, restType(t, err), cause.Error())
	}

	remove := calendars.EventCallBotInput{AuthenticatedWorkspaceUser: user, ID: id, Occurrence: &at, Bot: bot}
	m.EXPECT().RemoveBot(mock.Anything, ws, id, &at, bot, actor).Return(nil).Once()
	_, err = r.HandleDeleteEventCallBot(t.Context(), remove)
	require.NoError(t, err)
	m.EXPECT().RemoveBot(mock.Anything, ws, id, &at, bot, actor).Return(chats.ErrNotBotManager).Once()
	_, err = r.HandleDeleteEventCallBot(t.Context(), remove)
	assert.Equal(t, resterrors.NotAllowedToManageBot, restType(t, err))

	read := calendars.EventCallInput{AuthenticatedWorkspaceUser: user, ID: id, Occurrence: &at}
	m.EXPECT().CallConsents(mock.Anything, ws, id, &at, mock.Anything, actor).
		Return([]chats.CallConsent{{Bot: bot}}, nil).Once()
	resp, err = r.HandleGetEventCallConsent(t.Context(), read)
	require.NoError(t, err)
	list, ok := resp.Response.(callsrest.ConsentsOutput)
	require.True(t, ok)
	assert.Len(t, list.List, 1)
	m.EXPECT().CallConsents(mock.Anything, ws, id, &at, mock.Anything, actor).Return(nil, chats.ErrCallEnded).Once()
	_, err = r.HandleGetEventCallConsent(t.Context(), read)
	assert.Equal(t, resterrors.ConsentBotGone, restType(t, err))

	answer := calendars.PutEventCallConsentInput{
		AuthenticatedWorkspaceUser: user, ID: id, Occurrence: &at, Bot: bot, Answer: "accepted",
	}
	m.EXPECT().AnswerCallBot(mock.Anything, ws, id, &at, bot, accepted, mock.Anything, actor).
		Return(chats.CallConsent{Bot: bot, Answer: &accepted}, nil).Once()
	resp, err = r.HandlePutEventCallConsent(t.Context(), answer)
	require.NoError(t, err)
	out, ok := resp.Response.(callsrest.ConsentOutput)
	require.True(t, ok)
	assert.Equal(t, new("accepted"), out.Answer)
	m.EXPECT().AnswerCallBot(mock.Anything, ws, id, &at, bot, accepted, mock.Anything, actor).
		Return(chats.CallConsent{}, module.ErrNotInvited).Once()
	_, err = r.HandlePutEventCallConsent(t.Context(), answer)
	assert.Equal(t, resterrors.Forbidden, restType(t, err))
}

func Test_Resource_EventBotLimit(t *testing.T) {
	r, m := getInstance(t)
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	m.EXPECT().InviteBot(mock.Anything, ws, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(chats.BotInvitation{}, module.ErrTooManyBots).Once()
	_, err := r.HandlePostEventCallBot(t.Context(), calendars.PostEventCallBotInput{
		AuthenticatedWorkspaceUser: wsUser(t, ws, me, false),
	})
	assert.Equal(t, resterrors.EventBotLimit, restType(t, err))
}
