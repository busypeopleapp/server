package guests_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// eventCalls answers for the calendars, and keeps the guests told waiting.
type eventCalls struct {
	call    guests.EventCall
	err     error
	waiting []guests.WaitingGuest
}

func (c *eventCalls) GuestEventCall(context.Context, types.IDV7, types.IDV7) (guests.EventCall, error) {
	return c.call, c.err
}

func (c *eventCalls) GuestWaiting(_ context.Context, g guests.WaitingGuest) error {
	c.waiting = append(c.waiting, g)
	return nil
}

func Test_Instance_EventGuests_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	_, ann, _, _ := people(t, tx)
	ws, calendar, event := testhelpers.GetTestWorkspace(t).ID(), types.NewIDV7Random(), types.NewIDV7Random()
	insert(t, tx, `INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Acme', $2)`, ws, ws.String())
	insert(t, tx, `INSERT INTO calendars (workspace, id, kind, owner, name, visibility)
		VALUES ($1, $2, 'personal', $3, 'Work', 'public')`, ws, calendar, ann)
	insert(t, tx, `INSERT INTO calendars_events (workspace, id, calendar, uid, starts_at, ends_at, time_zone, title,
		created_by, call_enabled) VALUES ($1, $2, $3, 'x', NOW(), NOW() + INTERVAL '1 hour', 'UTC', 'Review', $4, TRUE)`,
		ws, event, calendar, ann)
	for _, e := range []string{"cleo@example.com", "dan@example.com", "eve@example.com"} {
		insert(t, tx, `INSERT INTO calendars_external_attendees (workspace, event, email, title)
			VALUES ($1, $2, $3, 'Review')`, ws, event, e)
	}
	m := getMocks(t)
	m.available(ws, true, true, true)
	m.inviting(t, ws, ann)
	m.workspaces.On("IsAdmin", mock.Anything, ws, ann).Return(false, nil).Maybe()
	m.workspaces.On("IsMember", mock.Anything, ws, ann).Return(true, nil).Maybe()
	m.workspaces.On("IsMember", mock.Anything, ws, ann, mock.Anything).Return(true, nil).Maybe()
	i := m.instance(db.NewDB(tx, tx))
	calls := &eventCalls{}
	i.SetEventCalls(calls)
	ctx := t.Context()
	end := time.Now().Add(13 * time.Hour).Truncate(time.Second)
	set := func(invite bool, emails ...string) map[string]string {
		t.Helper()
		tokens, err := i.SetEventGuests(ctx, tx, guests.EventGuests{
			Workspace: ws, Event: event, InvitedBy: &ann, Emails: emails, ExpiresAt: end,
		}, invite)
		require.NoError(t, err)
		return tokens
	}

	assert.Empty(t, set(false, "cleo@example.com"), "only with invite")
	tokens := set(true, "cleo@example.com", "dan@example.com")
	require.Len(t, tokens, 2)
	token := tokens["cleo@example.com"]
	assert.Empty(t, set(true, "cleo@example.com", "dan@example.com"), "they keep their link")
	another := func(emails ...string) map[string]string {
		t.Helper()
		more, err := i.LinkEventGuests(ctx, tx, ws, event, emails)
		require.NoError(t, err)
		return more
	}
	more := another("cleo@example.com", "eve@example.com")
	require.Len(t, more, 1, "only who may join")
	for _, one := range []string{token, more["cleo@example.com"]} {
		opened, err := i.OpenLink(ctx, one)
		require.NoError(t, err, "each link works")
		assert.Equal(t, "cleo@example.com", opened.Invitation.Email)
	}

	// In, with a code and a name.
	require.NoError(t, i.SendCode(ctx, token, i18n.DefaultLocale))
	session, _, err := i.NewSession(ctx, token, m.mails[len(m.mails)-1].Data.Title, guests.Device{})
	require.NoError(t, err)
	calls.call = guests.EventCall{Open: true}
	got, err := i.Call(ctx, token, session)
	require.NoError(t, err)
	assert.Equal(t, guests.CallWaiting, got.State)
	assert.Empty(t, calls.waiting, "the organizer is told once they gave their name")
	_, err = i.SetName(ctx, token, session, "Cleo")
	require.NoError(t, err)
	link, err := i.OpenLink(ctx, token)
	require.NoError(t, err)
	assert.Equal(t, guests.KindCall, link.Invitation.Kind())

	// Before the event.
	opens := time.Now().Add(time.Hour)
	calls.call = guests.EventCall{OpensAt: &opens}
	got, err = i.Call(ctx, token, session)
	require.NoError(t, err)
	assert.Equal(t, guests.Call{State: guests.CallEarly, OpensAt: &opens}, got)
	assert.Empty(t, calls.waiting, "not waiting before the event")
	_, err = i.JoinCall(ctx, token, session, "web")
	var early *guests.CallNotOpenError
	require.ErrorAs(t, err, &early)
	assert.Equal(t, &opens, early.OpensAt)

	// Nobody started it: the organizer is told. Then a member is in.
	occurrence := time.Now().Truncate(time.Second)
	calls.call = guests.EventCall{Open: true, Occurrence: occurrence}
	got, err = i.Call(ctx, token, session)
	require.NoError(t, err)
	assert.Equal(t, guests.Call{State: guests.CallWaiting}, got)
	assert.Equal(t, []guests.WaitingGuest{{
		Workspace: ws, Event: event, Occurrence: occurrence, Guest: link.Guest, Email: "cleo@example.com",
	}}, calls.waiting)
	_, err = i.JoinCall(ctx, token, session, "web")
	require.ErrorIs(t, err, chats.ErrNobodyInCall)
	call := chats.Call{
		Workspace: ws, ID: types.NewIDV7Random(), Event: &event, Participants: []chats.CallParticipant{{User: ann}},
	}
	insert(t, tx, `INSERT INTO chats_calls (workspace, id, event, kind, started_by) VALUES ($1, $2, $3, 'audio', $4)`,
		ws, call.ID, event, ann)
	calls.call = guests.EventCall{Open: true, Call: &call, Ongoing: []types.IDV7{call.ID}}
	got, err = i.Call(ctx, token, session)
	require.NoError(t, err)
	assert.Equal(t, guests.CallOpen, got.State)
	assert.Len(t, calls.waiting, 1, "not waiting with a member in")
	require.NotNil(t, got.Call)
	assert.Nil(t, got.Call.Event)
	m.chats.On("JoinCallAsGuest", mock.Anything, ws, call.ID, chats.CallGuest{ID: link.Guest, Name: "Cleo"}, "web").
		Return(chats.CallAccess{Call: call}, nil).Once()
	_, err = i.JoinCall(ctx, token, session, "web")
	require.NoError(t, err)
	insert(t, tx, `INSERT INTO chats_calls_guests (workspace, "call", guest, name, device)
		VALUES ($1, $2, $3, 'Cleo', 'web')`, ws, call.ID, link.Guest)
	i.CheckCallsOnce()

	// Of the calls going on of a series, theirs is the one that knows them.
	otherCall, reader := types.NewIDV7Random(), chats.CallReader{User: link.Guest, Guest: true, Locale: "en_US"}
	calls.call.Ongoing = []types.IDV7{otherCall, call.ID}
	m.chats.On("GuestCallConsents", mock.Anything, ws, otherCall, reader).Return(nil, chats.ErrNotInCall)
	m.chats.On("GuestCallConsents", mock.Anything, ws, call.ID, reader).Return([]chats.CallConsent{{}}, nil).Once()
	consents, err := i.CallConsents(ctx, token, session, "en_US")
	require.NoError(t, err)
	assert.Len(t, consents, 1)
	m.chats.On("GuestCallConsents", mock.Anything, ws, call.ID, reader).Return(nil, chats.ErrCallEnded).Once()
	_, err = i.CallConsents(ctx, token, session, "en_US")
	require.ErrorIs(t, err, chats.ErrNotInCall)
	calls.call.Ongoing = []types.IDV7{call.ID}
	m.chats.On("LeaveCallAsGuest", mock.Anything, ws, call.ID, link.Guest, "web").Return(nil).Once()
	require.NoError(t, i.LeaveCall(ctx, token, session, "web"))

	// Closed to them: taken out.
	calls.call, calls.err = guests.EventCall{}, guests.ErrCallEnded
	m.chats.On("RemoveCallGuest", mock.Anything, ws, call.ID, link.Guest).Return(nil).Once()
	i.CheckCallsOnce()
	_, err = i.Call(ctx, token, session)
	require.ErrorIs(t, err, guests.ErrCallEnded)
	require.NoError(t, i.LeaveCall(ctx, token, session, "web"))

	// Revoked by an admin: out, and the event does not invite them again.
	all, total, err := i.Invitations(ctx, guests.InvitationsParams{Workspace: ws, Limit: 10})
	require.NoError(t, err)
	require.Equal(t, int64(2), total)
	for _, v := range all {
		assert.Equal(t, "Review", v.EventTitle)
		assert.Equal(t, &event, v.Event)
		if v.Email == "cleo@example.com" {
			m.chats.On("RemoveCallGuest", mock.Anything, ws, call.ID, link.Guest, mock.Anything).Return(nil).Once()
			require.NoError(t, i.RevokeInvitation(ctx, ws, v.ID))
		}
	}
	for _, one := range []string{token, more["cleo@example.com"]} {
		_, err = i.OpenLink(ctx, one)
		require.ErrorIs(t, err, guests.ErrInvitationRevoked)
	}
	assert.Empty(t, another("cleo@example.com"), "no link once revoked")
	choices := map[string]*bool{}
	rows, err := tx.Query(ctx, `SELECT email, can_join_call FROM calendars_external_attendees WHERE event = $1`, event)
	require.NoError(t, err)
	for rows.Next() {
		var email string
		var can *bool
		require.NoError(t, rows.Scan(&email, &can))
		choices[email] = can
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, map[string]*bool{
		"cleo@example.com": new(false), "dan@example.com": new(true), "eve@example.com": nil,
	}, choices)

	// Not named when some members may not read it, nor once it is gone.
	insert(t, tx, `UPDATE calendars_events SET private = TRUE WHERE id = $1`, event)
	all, _, err = i.Invitations(ctx, guests.InvitationsParams{Workspace: ws, Limit: 10})
	require.NoError(t, err)
	assert.Empty(t, all[0].EventTitle)

	// No longer allowed, then again: another link. The event ends later.
	m.chats.On("RemoveCallGuest", mock.Anything, ws, call.ID, mock.Anything, mock.Anything).Return(nil)
	former := another("dan@example.com")["dan@example.com"]
	assert.Empty(t, set(true))
	_, err = i.OpenLink(ctx, tokens["dan@example.com"])
	require.ErrorIs(t, err, guests.ErrInvitationRevoked)
	again := set(true, "dan@example.com")["dan@example.com"]
	require.NotEmpty(t, again)
	for _, one := range []string{tokens["dan@example.com"], former} {
		_, err = i.OpenLink(ctx, one)
		require.ErrorIs(t, err, guests.ErrNoSuchLink, "the former ones are gone")
	}
	end = guests.NoEnd
	set(true, "dan@example.com")
	link, err = i.OpenLink(ctx, again)
	require.NoError(t, err)
	assert.True(t, guests.NoEnd.Equal(link.Invitation.ExpiresAt))

	// Over: nobody new.
	end = time.Now().Add(-time.Minute)
	assert.Empty(t, set(true, "dan@example.com", "eve@example.com"))
	_, err = i.OpenLink(ctx, again)
	require.ErrorIs(t, err, guests.ErrCallEnded)
}

func Test_Instance_EventGuests_Unavailable_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	ws, ann, bob, _ := people(t, tx)
	for name, c := range map[string]struct {
		on     bool
		by     *types.IDV7
		member bool
	}{
		"guest access off":        {false, &ann, true},
		"organizer left":          {true, &bob, false},
		"organizer's data erased": {true, nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			m := getMocks(t)
			m.available(ws, true, true, c.on)
			m.mailing.On("Enabled", mock.Anything).Return(true).Maybe()
			m.workspaces.On("IsMember", mock.Anything, ws, mock.Anything, mock.Anything).Return(c.member, nil).Maybe()
			tokens, err := m.instance(db.NewDB(tx, tx)).SetEventGuests(t.Context(), tx, guests.EventGuests{
				Workspace: ws, Event: types.NewIDV7Random(), InvitedBy: c.by, Emails: []string{"cleo@example.com"},
				ExpiresAt: guests.NoEnd,
			}, true)
			require.NoError(t, err)
			assert.Empty(t, tokens)
		})
	}
}

func Test_Instance_CountMails_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	ws, _, _, _ := people(t, tx)
	i := getMocks(t).instance(db.NewDB(tx, tx))
	count := func(cancelled bool, emails ...string) map[string]bool {
		t.Helper()
		out, err := i.CountMails(t.Context(), tx, ws, emails, cancelled)
		require.NoError(t, err)
		return out
	}
	for range guests.MaxChangeMails {
		require.True(t, count(false, "b@e.co")["b@e.co"])
	}
	assert.Equal(t, map[string]bool{"a@e.co": true}, count(false, "b@e.co", "a@e.co"))
	assert.Len(t, count(true, "b@e.co", "a@e.co"), 2, "cancellations still get through")
	insert(t, tx, `UPDATE guests_mails_sent SET sent = $1`, guests.MaxCancellationMails)
	assert.Empty(t, count(true, "b@e.co"))
	insert(t, tx, `UPDATE guests_mails_sent SET day = day - 1`)
	assert.Len(t, count(false, "b@e.co"), 1, "another day")
}
