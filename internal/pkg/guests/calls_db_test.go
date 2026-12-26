package guests_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_Calls_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	_, ann, bob, _ := people(t, tx)
	ws, channel := testhelpers.GetTestWorkspace(t).ID(), types.NewIDV7Random()
	insert(t, tx, `INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Acme', $2)`, ws, ws.String())
	insert(t, tx, `INSERT INTO chats (id, workspace, kind, visibility, name) VALUES ($1, $2, 'channel', 'public', 'x')`,
		channel, ws)
	call := chats.Call{
		Workspace: ws, ID: types.NewIDV7Random(), Chat: channel, StartedAt: time.Now(), StartedBy: &ann,
		Participants: []chats.CallParticipant{{User: ann}, {User: bob, LeftAt: new(time.Now())}},
	}
	insert(t, tx, `INSERT INTO chats_calls (workspace, id, chat, kind, started_by) VALUES ($1, $2, $3, 'audio', $4)`,
		ws, call.ID, channel, ann)
	m := getMocks(t)
	m.limits(100, 500)
	m.available(ws, true, true, true)
	m.inviting(t, ws, ann)
	m.users.On("Get", mock.Anything, mock.Anything).Return(testhelpers.GetTestUser(t, bob), nil).Maybe()
	m.workspaces.On("IsAdmin", mock.Anything, ws, mock.Anything).Return(false, nil).Maybe()
	m.workspaces.On("IsMember", mock.Anything, ws, mock.Anything).Return(true, nil).Maybe()
	actor := chats.Actor{User: ann}
	m.chats.On("HostedCall", mock.Anything, ws, channel, call.ID, actor).Return(call, nil).Maybe()
	i := m.instance(db.NewDB(tx, tx))
	ctx, l := t.Context(), i18n.DefaultLocale
	invite := func(emails ...string) ([]guests.Invitation, error) {
		return i.InviteToCall(ctx, ws, channel, call.ID, actor, emails)
	}
	lastToken := func() string {
		_, token, _ := strings.Cut(m.mails[len(m.mails)-1].Data.Action.Link, "#t=")
		return token
	}

	_, err := invite("1@e.co", "2@e.co", "3@e.co", "4@e.co", "5@e.co", "6@e.co")
	require.ErrorIs(t, err, guests.ErrTooManyCallGuests)
	sent, err := invite("1@e.co", "2@e.co", "3@e.co", "4@e.co", "cleo@example.com")
	require.NoError(t, err)
	require.Len(t, sent, 5)
	assert.Equal(t, guests.KindCall, sent[4].Kind())
	assert.WithinDuration(t, call.StartedAt.Add(chats.CallMaxDuration), sent[4].ExpiresAt, time.Second)
	_, err = invite("6@e.co")
	require.ErrorIs(t, err, guests.ErrTooManyCallGuests)
	old := lastToken()
	again, err := invite("CLEO@example.com")
	require.NoError(t, err, "again, they do not count twice")
	assert.Equal(t, sent[4].ID, again[0].ID)
	token := lastToken()
	_, err = i.OpenLink(ctx, old)
	require.ErrorIs(t, err, guests.ErrNoSuchLink)

	// In, with a code, then a name.
	require.NoError(t, i.SendCode(ctx, token, l))
	session, _, err := i.NewSession(ctx, token, m.mails[len(m.mails)-1].Data.Title, guests.Device{})
	require.NoError(t, err)
	_, err = i.JoinCall(ctx, token, session, "web")
	require.ErrorIs(t, err, guests.ErrInvalidName)
	_, err = i.SetName(ctx, token, session, "Cleo")
	require.NoError(t, err)
	_, err = i.Page(ctx, token, session)
	require.ErrorIs(t, err, guests.ErrNoSuchLink, "a call's link opens no page")
	link, err := i.OpenLink(ctx, token)
	require.NoError(t, err)
	guest := link.Guest

	m.chats.On("GuestCall", mock.Anything, ws, call.ID).Return(call, nil).Once()
	got, err := i.Call(ctx, token, session)
	require.NoError(t, err)
	assert.Equal(t, guests.CallOpen, got.State)
	assert.True(t, got.Call.Chat.Zero(), "nothing of the channel is told")
	assert.Nil(t, got.Call.StartedBy)
	require.Len(t, got.Call.Participants, 1, "who left is not told")
	waiting := call
	waiting.Participants = nil
	m.chats.On("GuestCall", mock.Anything, ws, call.ID).Return(waiting, nil).Once()
	got, err = i.Call(ctx, token, session)
	require.NoError(t, err)
	assert.Equal(t, guests.CallWaiting, got.State)

	m.chats.On("JoinCallAsGuest", mock.Anything, ws, call.ID, chats.CallGuest{ID: guest, Name: "Cleo"}, "web").
		Return(chats.CallAccess{Call: call}, nil).Once()
	access, err := i.JoinCall(ctx, token, session, "web")
	require.NoError(t, err)
	assert.True(t, access.Call.Chat.Zero())
	insert(
		t,
		tx,
		`INSERT INTO chats_calls_guests (workspace, "call", guest, name, device) VALUES ($1, $2, $3, 'C', 'web')`,
		ws,
		call.ID,
		guest,
	)

	// The bots of the call hear them if they accept.
	bot, accepted := types.NewIDV7Random(), repository.ChatCallBotAnswerAccepted
	reader := chats.CallReader{User: guest, Guest: true, Locale: repository.LocaleFrFR}
	m.chats.On("GuestCallConsents", mock.Anything, ws, call.ID, reader).
		Return([]chats.CallConsent{{Bot: bot}}, nil).Once()
	consents, err := i.CallConsents(ctx, token, session, repository.LocaleFrFR)
	require.NoError(t, err)
	assert.Equal(t, []chats.CallConsent{{Bot: bot}}, consents)
	m.chats.On("AnswerGuestCallBot", mock.Anything, ws, call.ID, bot, accepted, reader).
		Return(chats.CallConsent{Bot: bot, Answer: &accepted}, nil).Once()
	consent, err := i.AnswerCallBot(ctx, token, session, bot, accepted, repository.LocaleFrFR)
	require.NoError(t, err)
	assert.Equal(t, accepted, *consent.Answer)
	for _, c := range []struct{ got, want error }{
		{chats.ErrNotInCall, chats.ErrNotInCall},
		{chats.ErrBotGone, chats.ErrBotGone},
		{chats.ErrCallEnded, guests.ErrCallEnded},
	} {
		m.chats.On("AnswerGuestCallBot", mock.Anything, ws, call.ID, bot, accepted, reader).
			Return(chats.CallConsent{}, c.got).Once()
		_, err = i.AnswerCallBot(ctx, token, session, bot, accepted, repository.LocaleFrFR)
		require.ErrorIs(t, err, c.want)
	}
	_, err = i.CallConsents(ctx, token, "", repository.LocaleFrFR)
	require.Error(t, err, "without a session")

	// The check leaves them in, until the channel is not public any more.
	m.chats.On("GuestCall", mock.Anything, ws, call.ID).Return(call, nil).Once()
	i.CheckCallsOnce()
	m.chats.On("GuestCall", mock.Anything, ws, call.ID).Return(chats.Call{}, chats.ErrNotPublicChannel).Once()
	m.chats.On("RemoveCallGuest", mock.Anything, ws, call.ID, guest).Return(nil).Once()
	i.CheckCallsOnce()

	// Gone from the list, with a token that may still work: checked too.
	insert(t, tx, `UPDATE chats_calls_guests SET left_at = NOW() WHERE guest = $1`, guest)
	m.chats.On("GuestCall", mock.Anything, ws, call.ID).Return(chats.Call{}, chats.ErrNotPublicChannel).Once()
	m.chats.On("RemoveCallGuest", mock.Anything, ws, call.ID, guest).Return(nil).Once()
	i.CheckCallsOnce()
	insert(t, tx, `UPDATE chats_calls_guests SET left_at = NOW() - INTERVAL '11 minutes' WHERE guest = $1`, guest)
	i.CheckCallsOnce()

	// Revoked: out of the call at once.
	m.chats.On("RemoveCallGuest", mock.Anything, ws, call.ID, guest, mock.Anything).Return(nil).Once()
	require.NoError(t, i.RevokeCallInvitation(ctx, ws, channel, call.ID, actor, again[0].ID))
	_, err = i.JoinCall(ctx, token, session, "web")
	require.ErrorIs(t, err, guests.ErrInvitationRevoked)
	require.ErrorIs(t, i.RevokePageInvitation(ctx, ws, page(t, m, ws), documents.Viewer{User: ann}, sent[0].ID),
		guests.ErrNoSuchInvitation, "not through a page")
	list, err := i.CallInvitations(ctx, ws, channel, call.ID, actor)
	require.NoError(t, err)
	assert.Len(t, list, 5)

	// They all end with the call.
	insert(t, tx, `UPDATE chats_calls SET ended_at = NOW(), end_reason = 'empty' WHERE id = $1`, call.ID)
	_, err = invite("cleo@example.com")
	require.NoError(t, err)
	_, err = i.OpenLink(ctx, lastToken())
	require.ErrorIs(t, err, guests.ErrCallEnded)
	all, total, err := i.Invitations(
		ctx,
		guests.InvitationsParams{Workspace: ws, State: guests.StateExpired, Limit: 10},
	)
	require.NoError(t, err)
	assert.Equal(t, int64(5), total)
	assert.Equal(t, guests.StateExpired, all[0].State())
	assert.Equal(t, "x", all[0].ChatName)
	require.NotNil(t, all[0].Chat)
	assert.Equal(t, channel, *all[0].Chat)
}

// page sets a page anyone manages.
func page(t *testing.T, m *mocks, ws types.IDV7) types.IDV7 {
	t.Helper()
	d := documents.Document{ID: types.NewIDV7Random(), Workspace: ws, Profile: documents.ProfilePage}
	m.manages(ws, d, always(nil))
	return d.ID
}
