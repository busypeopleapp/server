package callsrest_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/callsrest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func TestNewBotInvitationOutput(t *testing.T) {
	ada := types.NewIDV7Random()
	bot := chats.CallBot{
		ID: types.NewIDV7Random(), User: types.NewIDV7Random(), Integration: types.NewIDV7Random(), Name: "Minutes",
		State: chats.CallBotInvited, InvitedBy: &chats.CallBotInviter{User: ada, Name: "Ada"},
		ExpiresAt: new(time.Unix(60, 0)),
	}
	out := callsrest.NewBotInvitationOutput(chats.BotInvitation{
		Call: chats.Call{Bots: []chats.CallBot{bot}, CanRemoveBot: true}, Bot: bot, ProjectHidden: true,
	})
	assert.True(t, out.ProjectHidden)
	assert.Equal(t, "invited", out.Bot.State)
	assert.Equal(t, &callsrest.CallBotInviterOutput{User: ada, Name: "Ada"}, out.Bot.InvitedBy)
	assert.Equal(t, []callsrest.CallBotOutput{out.Bot}, out.Call.Bots)
	assert.True(t, out.Call.CanRemoveBot)
	assert.False(t, out.Call.CanInviteBot)

	assert.NotNil(t, callsrest.NewCallOutput(chats.Call{}).Bots, "a list, even empty")
}

func TestNewConsentsOutput(t *testing.T) {
	assert.NotNil(t, callsrest.NewConsentsOutput(nil).List)
	cleo, answer := types.NewIDV7Random(), repository.ChatCallBotAnswerRefused
	list := callsrest.NewConsentsOutput([]chats.CallConsent{
		{Reason: "Minutes", ReasonLocale: "fr_FR", PrivacyURL: "https://bot.example.com", PrivacyLocale: "en_US"},
		{Answer: &answer, AnswerNumber: 2, Heard: []chats.HeardPerson{{User: cleo, External: true}}},
	}).List
	require.Len(t, list, 2)
	assert.Equal(t, callsrest.ConsentReasonOutput{Text: "Minutes", Locale: "fr_FR"}, list[0].Reason)
	assert.Equal(t, callsrest.ConsentLinkOutput{URL: "https://bot.example.com", Locale: "en_US"}, list[0].PrivacyURL)
	assert.Equal(t, new("refused"), list[1].Answer)
	assert.Equal(t, []callsrest.HeardPersonOutput{{User: cleo, External: true}}, list[1].Heard)

	data, err := json.Marshal(list[0])
	require.NoError(t, err)
	assert.Contains(t, string(data), `"answer":null`, "said, before any answer")
	assert.Contains(t, string(data), `"heard":[]`)
}

func TestBotErrors(t *testing.T) {
	for cause, want := range map[error]resterrors.ErrorType{
		chats.ErrBotAlreadyInCall:    resterrors.BotAlreadyInCall,
		chats.ErrBotCannotJoinCalls:  resterrors.BotCannotJoinCalls,
		chats.ErrBotNotAllowedInCall: resterrors.BotNotAllowedInThisCall,
		chats.ErrNotBotManager:       resterrors.NotAllowedToManageBot,
		chats.ErrNoSuchBot:           resterrors.NotFound,
		projects.ErrNoSuchProject:    resterrors.NotFound,
	} {
		got := callsrest.BotError(t.Context(), cause)
		require.NotNil(t, got, cause.Error())
		assert.Equal(t, want, got.Type, cause.Error())
	}
	for cause, want := range map[error]resterrors.ErrorType{
		chats.ErrNotInCall:        resterrors.ConsentNotInCall,
		chats.ErrBotGone:          resterrors.ConsentBotGone,
		chats.ErrCallEnded:        resterrors.ConsentBotGone,
		chats.ErrInvalidBotAnswer: resterrors.InvalidRequest,
	} {
		got := callsrest.ConsentError(t.Context(), cause)
		require.NotNil(t, got, cause.Error())
		assert.Equal(t, want, got.Type, cause.Error())
	}
	other := errors.New("other")
	assert.Nil(t, callsrest.BotError(t.Context(), other))
	assert.Nil(t, callsrest.ConsentError(t.Context(), other))
}
