package callbots_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/callsrest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resources/callbots"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func caller(t *testing.T, ws, bot types.IDV7) workspace.AuthenticatedWorkspaceUser {
	t.Helper()
	var in workspace.AuthenticatedWorkspaceUser
	in.WorkspaceID = ws
	in.User = testhelpers.GetTestUser(t, bot)
	return in
}

func Test_Resources_Read(t *testing.T) {
	ws, me, ada := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	r, m := getInstance(t)
	user, accepted := caller(t, ws, me), repository.ChatCallBotAnswerAccepted
	topic := chats.BotCall{
		ID:        types.NewIDV7Random(),
		Call:      types.NewIDV7Random(),
		Kind:      chats.BotCallInTopic,
		State:     chats.CallBotListening,
		InvitedBy: &chats.CallBotInviter{User: ada, Name: "Ada"},
		Chat:      &chats.BotCallChat{Name: "Fix it"},
		Task: &chats.BotCallTask{
			Number:   12,
			Name:     "Fix it",
			Assignee: &chats.BotCallAttendee{User: ada, Name: "Ada"},
		},
		Project: &chats.BotCallProject{Name: "Site"},
		Participants: []chats.BotCallPerson{
			{User: ada, Name: "Ada", Present: true, Answer: &accepted}, {Name: "Cleo", External: true},
		},
	}
	event := chats.BotCall{Kind: chats.BotCallInEvent, Event: &chats.BotCallEvent{
		Title: "Review", Start: time.Unix(0, 0), Attendees: []chats.BotCallAttendee{{User: ada, Name: "Ada"}},
	}}
	m.EXPECT().CallsOfBot(mock.Anything, ws, me).Return([]chats.BotCall{topic, event}, nil).Once()
	resp, err := r.HandleGetList(t.Context(), callbots.ListInput{AuthenticatedWorkspaceUser: user})
	require.NoError(t, err)
	out, ok := resp.Response.(callbots.ListOutput)
	require.True(t, ok)
	require.Len(t, out.List, 2)
	first, second := out.List[0], out.List[1]
	assert.Equal(t, "topic", first.Kind)
	assert.Equal(t, "listening", first.State)
	assert.Equal(t, &callsrest.CallBotInviterOutput{User: ada, Name: "Ada"}, first.InvitedBy)
	assert.Equal(t, "Fix it", first.Chat.Name)
	assert.Equal(t, int64(12), first.Task.Number)
	assert.Equal(t, &callbots.AttendeeOutput{User: ada, Name: "Ada"}, first.Task.Assignee)
	assert.Equal(t, "Site", first.Project.Name)
	assert.Equal(t, []callbots.PersonOutput{
		{User: ada, Name: "Ada", Present: true, Answer: new("accepted")}, {Name: "Cleo", External: true},
	}, first.Participants)
	assert.Equal(t, "event", second.Kind)
	assert.Equal(t, "Review", second.Event.Title)
	assert.Len(t, second.Event.Attendees, 1)
	assert.NotNil(t, second.Participants)

	in := callbots.BotInput{AuthenticatedWorkspaceUser: user, Bot: topic.ID}
	m.EXPECT().CallOfBot(mock.Anything, ws, topic.ID, me).Return(topic, nil).Once()
	resp, err = r.HandleGetOne(t.Context(), in)
	require.NoError(t, err)
	assert.Equal(t, first, resp.Response)
	m.EXPECT().CallOfBot(mock.Anything, ws, topic.ID, me).Return(chats.BotCall{}, chats.ErrNoSuchBot).Once()
	_, err = r.HandleGetOne(t.Context(), in)
	assert.Equal(t, resterrors.NotFound, restType(t, err))
}

func Test_Resources_JoinLeave(t *testing.T) {
	ws, me, bot := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	r, m := getInstance(t)
	user := caller(t, ws, me)
	in := callbots.JoinInput{
		AuthenticatedWorkspaceUser: user, Bot: bot, Device: "one",
		Reason:     map[string]string{"en_US": "Minutes"},
		PrivacyURL: map[string]string{"en_US": "https://bot.example.com"},
	}
	m.EXPECT().RequireEnabled(mock.Anything, ws).Return(nil)
	m.EXPECT().JoinCallAsBot(mock.Anything, chats.JoinBotParams{
		Workspace: ws, Bot: bot, User: me, Device: "one", Reason: in.Reason, PrivacyURL: in.PrivacyURL,
	}).Return(chats.CallAccess{
		SFU: &chats.SFUAccess{URL: "wss://sfu.example.com", Token: "t"}, ICEServers: []chats.ICEServer{{}},
	}, chats.BotCall{ID: bot}, nil).Once()
	resp, err := r.HandlePostJoin(t.Context(), in)
	require.NoError(t, err)
	out, ok := resp.Response.(callbots.AccessOutput)
	require.True(t, ok)
	assert.Equal(t, bot, out.Call.ID)
	assert.Equal(t, "t", out.SFU.Token)
	assert.Len(t, out.ICEServers, 1)

	for cause, want := range map[error]resterrors.ErrorType{
		&chats.InvalidBotTextsError{Problems: []string{"no en_US"}}: resterrors.InvalidRequest,
		chats.ErrNoSuchBot:            resterrors.NotFound,
		chats.ErrBotInvitationExpired: resterrors.BotInvitationExpired,
		chats.ErrBotGone:              resterrors.Gone,
		chats.ErrCallEnded:            resterrors.Gone,
		chats.ErrBotNotAllowedInCall:  resterrors.BotNotAllowedInThisCall,
		chats.ErrBotTextsChanged:      resterrors.Conflict,
		chats.ErrCallQuota:            resterrors.PlanQuota,
		chats.ErrNoMediaServer:        resterrors.NoMediaServer,
		chats.ErrInvalidDevice:        resterrors.InvalidRequest,
	} {
		m.EXPECT().JoinCallAsBot(mock.Anything, mock.Anything).
			Return(chats.CallAccess{}, chats.BotCall{}, cause).Once()
		_, err = r.HandlePostJoin(t.Context(), in)
		assert.Equal(t, want, restType(t, err), cause.Error())
	}

	leave := callbots.BotInput{AuthenticatedWorkspaceUser: user, Bot: bot}
	m.EXPECT().LeaveCallAsBot(mock.Anything, ws, bot, me).Return(nil).Once()
	_, err = r.HandlePostLeave(t.Context(), leave)
	require.NoError(t, err)
	other := errors.New("other")
	m.EXPECT().LeaveCallAsBot(mock.Anything, ws, bot, me).Return(other).Once()
	_, err = r.HandlePostLeave(t.Context(), leave)
	require.ErrorIs(t, err, other)
}

func Test_Resources_Refuse(t *testing.T) {
	ws, me, bot := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	r, m := getInstance(t)
	in := callbots.RefuseInput{
		AuthenticatedWorkspaceUser: caller(t, ws, me), Bot: bot, Reason: map[string]string{"en_US": "Not set up"},
	}
	params := chats.RefuseBotParams{Workspace: ws, Bot: bot, User: me, Reason: in.Reason}
	m.EXPECT().RefuseCallAsBot(mock.Anything, params).Return(nil).Once()
	_, err := r.HandlePostRefuse(t.Context(), in)
	require.NoError(t, err)
	for cause, want := range map[error]resterrors.ErrorType{
		&chats.InvalidBotTextsError{Problems: []string{"no en_US"}}: resterrors.InvalidRequest,
		chats.ErrNoSuchBot: resterrors.NotFound,
	} {
		m.EXPECT().RefuseCallAsBot(mock.Anything, params).Return(cause).Once()
		_, err = r.HandlePostRefuse(t.Context(), in)
		assert.Equal(t, want, restType(t, err), cause.Error())
	}
}

func Test_Resources_Join_ChatsOff(t *testing.T) {
	r, m := getInstance(t)
	m.EXPECT().RequireEnabled(mock.Anything, mock.Anything).Return(chats.ErrDisabled).Once()
	_, err := r.HandlePostJoin(t.Context(), callbots.JoinInput{
		AuthenticatedWorkspaceUser: caller(t, types.NewIDV7Random(), types.NewIDV7Random()),
	})
	assert.Equal(t, resterrors.Forbidden, restType(t, err))
}

func restType(t *testing.T, err error) resterrors.ErrorType {
	t.Helper()
	restErr, ok := errors.AsType[*resterrors.Error](err)
	require.True(t, ok, "not a REST error: %v", err)
	return restErr.Type
}
