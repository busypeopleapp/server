package guest_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/rest/callsrest"
	"busypeople.tech/server/internal/pkg/rest/resources/guest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_CallConsent(t *testing.T) {
	r, m := getGuests(t)
	bot, refused := types.NewIDV7Random(), repository.ChatCallBotAnswerRefused
	m.EXPECT().CallConsents(mock.Anything, "secret", "token", mock.Anything).
		Return([]chats.CallConsent{{Bot: bot}}, nil).Once()
	resp, err := r.HandleGetCallConsent(t.Context(), guest.SessionInput{Link: "secret", GuestSession: "token"})
	require.NoError(t, err)
	list, ok := resp.Response.(callsrest.ConsentsOutput)
	require.True(t, ok)
	assert.Len(t, list.List, 1)

	in := guest.PutCallConsentInput{Link: "secret", GuestSession: "token", Bot: bot, Answer: "refused"}
	m.EXPECT().AnswerCallBot(mock.Anything, "secret", "token", bot, refused, mock.Anything).
		Return(chats.CallConsent{Bot: bot, Answer: &refused, AnswerNumber: 1}, nil).Once()
	resp, err = r.HandlePutCallConsent(t.Context(), in)
	require.NoError(t, err)
	out, ok := resp.Response.(callsrest.ConsentOutput)
	require.True(t, ok)
	assert.Equal(t, new("refused"), out.Answer)

	for cause, want := range map[error]resterrors.ErrorType{
		chats.ErrNotInCall:   resterrors.ConsentNotInCall,
		chats.ErrBotGone:     resterrors.ConsentBotGone,
		guests.ErrCallEnded:  resterrors.GuestCallEnded,
		chats.ErrCallEnded:   resterrors.GuestCallEnded,
		guests.ErrNoSuchLink: resterrors.GuestLinkInvalid,
	} {
		m.EXPECT().AnswerCallBot(mock.Anything, "secret", "token", bot, refused, mock.Anything).
			Return(chats.CallConsent{}, cause).Once()
		_, err = r.HandlePutCallConsent(t.Context(), in)
		restErr, isREST := errors.AsType[*resterrors.Error](err)
		require.True(t, isREST, cause.Error())
		assert.Equal(t, want, restErr.Type, cause.Error())
	}
}
