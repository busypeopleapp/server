package guests_test

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/geoip"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_Sessions_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, migration, sessionsMigration, "20261217160000_add_device_to_guests_sessions.sql")
	_, ann, _, page := people(t, tx)
	ws := testhelpers.GetTestWorkspace(t).ID()
	insert(t, tx, `INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Acme', $2)`, ws, ws.String())
	insert(t, tx, `UPDATE documents SET workspace = $1 WHERE id = $2`, ws, page.ID)
	other := page
	other.ID = types.NewIDV7Random()
	insert(t, tx, `INSERT INTO documents (id, workspace, profile, name) VALUES ($1, $2, 'page', 'Plan')`, other.ID, ws)
	m := getMocks(t)
	m.limits(100, 500)
	m.available(ws, true, true, true)
	m.manages(ws, page, always(nil))
	m.manages(ws, other, always(nil))
	m.inviting(t, ws, ann)
	m.workspaces.On("IsMember", mock.Anything, ws, mock.Anything).Return(true, nil).Maybe()
	m.workspaces.On("IsAdmin", mock.Anything, ws, mock.Anything).Return(false, nil).Maybe()
	i := m.instance(db.NewDB(tx, tx))
	ctx, l := t.Context(), i18n.DefaultLocale

	invite := func(page documents.Document, email string) (guests.Invitation, string) {
		t.Helper()
		out, err := i.InviteToPage(ctx, ws, page.ID, documents.Viewer{User: ann}, []string{email}, true)
		require.NoError(t, err)
		_, token, _ := strings.Cut(m.mails[len(m.mails)-1].Data.Action.Link, "#t=")
		return out[0], token
	}
	code := func(token string) string {
		t.Helper()
		// As if the last one was long ago.
		insert(t, tx, `UPDATE guests_codes SET sent_at = NOW() - INTERVAL '2 minutes'`)
		require.NoError(t, i.SendCode(ctx, token, l))
		return m.mails[len(m.mails)-1].Data.Title
	}
	wrong := func(code string) string {
		if code == "000000" {
			return "000001"
		}
		return "000000"
	}

	first, token := invite(page, "cleo@example.com")
	link, err := i.OpenLink(ctx, token)
	require.NoError(t, err)
	assert.Equal(t, first.ID, link.Invitation.ID)
	assert.Equal(t, guests.StatePending, link.Invitation.State(), "opening the link records nothing")
	_, _, err = i.NewSession(ctx, token, "123456", guests.Device{})
	require.ErrorIs(t, err, guests.ErrCodeExpired, "none was asked for")

	// Wrong codes, until the code is lost.
	good := code(token)
	require.Len(t, good, guests.CodeLength)
	for left := guests.CodeAttempts - 1; left > 0; left-- {
		_, _, err = i.NewSession(ctx, token, wrong(good), guests.Device{})
		var invalid *guests.InvalidCodeError
		require.ErrorAs(t, err, &invalid)
		assert.Equal(t, left, invalid.AttemptsLeft)
	}
	for _, c := range []string{wrong(good), good} {
		_, _, err = i.NewSession(ctx, token, c, guests.Device{})
		require.ErrorIs(t, err, guests.ErrTooManyAttempts)
	}

	// Too soon, then another code, which works once.
	var soon *guests.CodeTooSoonError
	require.ErrorAs(t, i.SendCode(ctx, token, l), &soon)
	assert.Positive(t, soon.RetryIn)
	assert.LessOrEqual(t, soon.RetryIn, guests.CodeResendDelay)
	good = code(token)
	ip := net.ParseIP("203.0.113.7")
	m.geoip.On("Lookup", ip).Return(geoip.Location{Country: "FR", Region: "Brittany", City: "Brest"}, true).Once()
	session, s, err := i.NewSession(ctx, token, good, guests.Device{
		UserAgent: "Mozilla/5.0 " + strings.Repeat("x", 300), IP: ip,
	})
	require.NoError(t, err)
	var agent, at, country, region string
	require.NoError(t, tx.QueryRow(ctx, `SELECT user_agent, HOST(ip), country, region FROM guests_sessions`).
		Scan(&agent, &at, &country, &region))
	assert.Len(t, agent, 256)
	assert.Equal(t, []string{"203.0.113.7", "FR", "Brittany"}, []string{at, country, region})
	assert.Empty(t, s.Name)
	assert.WithinDuration(t, time.Now().Add(guests.SessionLifetime), s.ExpiresAt, time.Minute)
	_, _, err = i.NewSession(ctx, token, good, guests.Device{})
	require.ErrorIs(t, err, guests.ErrCodeExpired)
	link, _, err = i.Authenticate(ctx, token, session)
	require.NoError(t, err)
	assert.Equal(t, guests.StateAccepted, link.Invitation.State())

	// An expired code.
	good = code(token)
	insert(t, tx, `UPDATE guests_codes SET expires_at = NOW()`)
	_, _, err = i.NewSession(ctx, token, good, guests.Device{})
	require.ErrorIs(t, err, guests.ErrCodeExpired)

	// The name is theirs everywhere, and on the next invitations.
	s, err = i.SetName(ctx, token, session, "  Cleo B. ")
	require.NoError(t, err)
	assert.Equal(t, "Cleo B.", s.Name)
	second, secondToken := invite(other, "Cleo@example.com")
	assert.Equal(t, "Cleo B.", second.Name)

	// The same browser opens their other link without a code; nobody
	// else's.
	link2, s, err := i.Authenticate(ctx, secondToken, session)
	require.NoError(t, err)
	assert.Equal(t, link.Guest, link2.Guest)
	assert.Equal(t, "Cleo B.", s.Name)
	link2, err = i.OpenLink(ctx, secondToken)
	require.NoError(t, err)
	assert.Equal(t, guests.StateAccepted, link2.Invitation.State())
	_, danToken := invite(page, "dan@example.com")
	_, _, err = i.Authenticate(ctx, danToken, session)
	require.ErrorIs(t, err, guests.ErrNoSuchSession)
	// Nor is a code of one of use to the other.
	_, _, err = i.NewSession(ctx, danToken, code(secondToken), guests.Device{})
	require.ErrorIs(t, err, guests.ErrCodeExpired)

	// Ten codes a day.
	insert(t, tx, `UPDATE guests_codes SET sent = $1, sent_at = NOW() - INTERVAL '2 minutes'`, guests.CodesPerDay)
	require.ErrorIs(t, i.SendCode(ctx, token, l), guests.ErrCodeTooSoon)
	insert(t, tx, `UPDATE guests_codes SET day = day - 1`)
	require.NoError(t, i.SendCode(ctx, token, l))

	// The page in the trash, then back.
	insert(t, tx, `UPDATE documents SET trashed_at = NOW() WHERE id = $1`, page.ID)
	_, _, err = i.Authenticate(ctx, token, session)
	require.ErrorIs(t, err, guests.ErrLinkUnavailable)
	insert(t, tx, `UPDATE documents SET trashed_at = NULL WHERE id = $1`, page.ID)

	// Revoked, invited again, expired.
	require.NoError(t, i.RevokeInvitation(ctx, ws, first.ID))
	_, _, err = i.Authenticate(ctx, token, session)
	require.ErrorIs(t, err, guests.ErrInvitationRevoked)
	_, renewed := invite(page, "cleo@example.com")
	_, err = i.OpenLink(ctx, token)
	require.ErrorIs(t, err, guests.ErrNoSuchLink)
	_, _, err = i.Authenticate(ctx, renewed, session)
	require.NoError(t, err)
	insert(t, tx, `UPDATE guests_invitations SET expires_at = NOW() WHERE id = $1`, first.ID)
	_, _, err = i.Authenticate(ctx, renewed, session)
	require.ErrorIs(t, err, guests.ErrInvitationExpired)

	// A session over.
	insert(t, tx, `UPDATE guests_sessions SET expires_at = NOW()`)
	_, _, err = i.Authenticate(ctx, secondToken, session)
	require.ErrorIs(t, err, guests.ErrNoSuchSession)
}
