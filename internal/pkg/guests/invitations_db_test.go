package guests_test

import (
	"crypto/sha256"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// The migrations of the guests.
const (
	migration         = "20261217103336_create_guests_invitations.sql"
	sessionsMigration = "20261217110850_create_guests_sessions.sql"
)

// people inserts a workspace, two of its members and a page of it.
func people(t *testing.T, tx pgx.Tx) (types.IDV7, types.IDV7, types.IDV7, documents.Document) {
	t.Helper()
	ws, ann, bob := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	insert(t, tx, `INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Acme', $2)`, ws, ws.String())
	for _, u := range []types.IDV7{ann, bob} {
		insert(t, tx, `INSERT INTO users (id, email, instance_admin, active) VALUES ($1, $2, FALSE, TRUE)`,
			u, u.String()+"@busy.test")
		insert(t, tx, `INSERT INTO users_workspaces ("user", workspace, active) VALUES ($1, $2, TRUE)`, u, ws)
	}
	page := documents.Document{
		ID: types.NewIDV7Random(), Workspace: ws, Profile: documents.ProfilePage, Name: "Contract",
	}
	insert(t, tx, `INSERT INTO documents (id, workspace, profile, name) VALUES ($1, $2, 'page', $3)`,
		page.ID, ws, page.Name)
	return ws, ann, bob, page
}

func Test_Instance_Invitations_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, migration, sessionsMigration)
	ws, ann, bob, page := people(t, tx)
	m := getMocks(t)
	m.limits(100, 500)
	m.available(ws, true, true, true)
	m.manages(ws, page, always(nil))
	m.inviting(t, ws, ann)
	m.users.On("Get", mock.Anything, bob).Return(testhelpers.GetTestUser(t, bob), nil).Maybe()
	m.workspaces.On("IsMember", mock.Anything, ws, mock.Anything).Return(true, nil).Maybe()
	m.workspaces.On("IsAdmin", mock.Anything, ws, mock.Anything).Return(false, nil).Maybe()
	i := m.instance(db.NewDB(tx, tx))
	q := repository.New(tx)
	list := func(state guests.State) ([]guests.Invitation, int64) {
		t.Helper()
		out, total, err := i.Invitations(t.Context(), guests.InvitationsParams{Workspace: ws, State: state, Limit: 10})
		require.NoError(t, err)
		return out, total
	}

	sent, err := i.InviteToPage(t.Context(), ws, page.ID, documents.Viewer{User: ann},
		[]string{"Cleo@example.com", "dan@example.com"}, true)
	require.NoError(t, err)
	require.Len(t, sent, 2)
	assert.Equal(t, "cleo@example.com", sent[0].Email)
	assert.WithinDuration(t, time.Now().Add(7*24*time.Hour), sent[0].ExpiresAt, time.Minute)
	require.Len(t, m.mails, 2)
	_, token, ok := strings.Cut(m.mails[0].Data.Action.Link, "#t=")
	require.True(t, ok)
	hash := sha256.Sum256([]byte(token))
	var kept int
	require.NoError(t, tx.QueryRow(t.Context(), `SELECT COUNT(*) FROM guests_invitations WHERE token_hash = $1`,
		hash[:]).Scan(&kept))
	assert.Equal(t, 1, kept)

	// Opened, then expired.
	insert(t, tx, `UPDATE guests_invitations SET opened_at = NOW() WHERE id = $1`, sent[0].ID)
	out, total := list(guests.StateAccepted)
	require.Len(t, out, 1)
	assert.Equal(t, int64(1), total)
	assert.Equal(t, "Contract", out[0].DocumentName)
	insert(t, tx, `UPDATE guests_invitations SET expires_at = NOW() WHERE id = $1`, sent[0].ID)
	out, _ = list(guests.StateExpired)
	assert.Len(t, out, 1)

	// Invited again, by someone else: the same invitation, with a new link.
	again, err := i.InviteToPage(
		t.Context(),
		ws,
		page.ID,
		documents.Viewer{User: bob},
		[]string{"cleo@example.com"},
		false,
	)
	require.NoError(t, err)
	assert.Equal(t, sent[0].ID, again[0].ID)
	assert.False(t, again[0].CanApprove)
	assert.Equal(t, &bob, again[0].InvitedBy)
	require.NoError(t, tx.QueryRow(t.Context(), `SELECT COUNT(*) FROM guests_invitations WHERE token_hash = $1`,
		hash[:]).Scan(&kept))
	assert.Zero(t, kept, "the former link is gone")
	_, total = list(guests.StatePending)
	assert.Equal(t, int64(2), total)

	// Revoked: of this page, of this workspace, and twice without a fuss.
	require.ErrorIs(t, i.RevokeInvitation(t.Context(), types.NewIDV7Random(), sent[1].ID), guests.ErrNoSuchInvitation)
	viewer := documents.Viewer{User: ann}
	require.ErrorIs(t, i.RevokePageInvitation(t.Context(), ws, page.ID, viewer, types.NewIDV7Random()),
		guests.ErrNoSuchInvitation)
	require.NoError(t, i.RevokePageInvitation(t.Context(), ws, page.ID, viewer, sent[1].ID))
	require.NoError(t, i.RevokeInvitation(t.Context(), ws, sent[1].ID))
	out, _ = list(guests.StateRevoked)
	require.Len(t, out, 1)
	assert.Equal(t, "dan@example.com", out[0].Email)

	// Who invited leaves the workspace, then has their data erased.
	require.NoError(t, q.RevokeGuestInvitationsOf(t.Context(), &repository.RevokeGuestInvitationsOfParams{
		Workspace: ws, UserID: bob,
	}))
	_, total = list(guests.StateRevoked)
	assert.Equal(t, int64(2), total)
	n, err := q.EraseGuestInvitations(t.Context(), &repository.EraseGuestInvitationsParams{Workspace: ws, UserID: bob})
	require.NoError(t, err)
	assert.Equal(t, int64(2), n, "their invitation, and their count of the day")
	all, total := list("")
	assert.Equal(t, int64(2), total)
	for _, v := range all {
		assert.Equal(t, v.Email == "cleo@example.com", v.InvitedBy == nil, v.Email)
	}

	// A page of the list past its end.
	out, _, err = i.Invitations(t.Context(), guests.InvitationsParams{Workspace: ws, Limit: 1, Offset: 1})
	require.NoError(t, err)
	assert.Len(t, out, 1)
}

func Test_Instance_CleanupOnce_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, migration, sessionsMigration)
	ws, ann, _, page := people(t, tx)
	m := getMocks(t)
	m.settings.On("GetUint16", mock.Anything, guests.SettingsCategory, guests.SettingsRetentionDays).
		Return(uint16(90), nil)
	i := m.instance(db.NewDB(tx, tx))
	days := func(n int) time.Time { return time.Now().Add(time.Duration(n) * 24 * time.Hour) }

	invitation := func(email string, expires time.Time, revoked *time.Time) {
		insert(t, tx, `INSERT INTO guests (workspace, email) VALUES ($1, $2)`, ws, email)
		insert(t, tx, `INSERT INTO guests_invitations (workspace, email, document, token_hash, expires_at, revoked_at)
			VALUES ($1, $2, $3, $4, $5, $6)`, ws, email, page.ID, []byte(email), expires, revoked)
	}
	invitation("open@e.co", days(1), nil)
	invitation("expired@e.co", days(-80), nil)
	invitation("old@e.co", days(-91), nil)
	invitation("revoked@e.co", days(5), new(days(-91)))

	cal := types.NewIDV7Random()
	insert(t, tx, `INSERT INTO calendars (workspace, id, kind, owner, name, visibility)
		VALUES ($1, $2, 'personal', $3, 'Work', 'public')`, ws, cal, ann)
	attendee := func(email string, end time.Time, rule *string, last *time.Time) (types.IDV7, types.IDV7) {
		event, id := types.NewIDV7Random(), types.NewIDV7Random()
		insert(t, tx, `INSERT INTO calendars_events (workspace, id, calendar, uid, starts_at, ends_at, last_ends_at,
			time_zone, rrule, title) VALUES ($1, $2, $3, $4, $5, $5, $6, 'UTC', $7, 'Review')`,
			ws, event, cal, event.String(), end, last, rule)
		insert(t, tx, `INSERT INTO calendars_external_attendees (workspace, id, event, email, title)
			VALUES ($1, $2, $3, $4, 'Review')`, ws, id, event, email)
		for _, kind := range []string{"calendar.answer", "calendar.guest_waiting"} {
			insert(t, tx, `INSERT INTO notifications (workspace, "user", kind, data)
				VALUES ($1, $2, $3, jsonb_build_object('external', jsonb_build_object('id', $4::TEXT)))`,
				ws, ann, kind, id.String())
		}
		return event, id
	}
	rule := new("FREQ=DAILY")
	attendee("recent@e.co", days(-80), nil, new(days(-80)))
	attendee("past@e.co", days(-91), nil, new(days(-91)))
	attendee("endless@e.co", days(-200), rule, nil)
	attendee("ended@e.co", days(-200), rule, new(days(-91)))
	moved, _ := attendee("moved@e.co", days(-200), rule, new(days(-91)))
	insert(t, tx, `INSERT INTO calendars_events (workspace, calendar, uid, parent, recurrence_id, starts_at, ends_at,
		time_zone, title) VALUES ($1, $2, $3, $4, $5, $6, $6, 'UTC', 'Review')`,
		ws, cal, moved.String(), moved, days(-100), days(-10))
	deleted, _ := attendee("deleted@e.co", days(3), nil, new(days(3)))
	insert(t, tx, `DELETE FROM calendars_events WHERE id = $1`, deleted)
	_, cancelled := attendee("cancelled@e.co", days(3), nil, new(days(3)))
	insert(t, tx, `UPDATE calendars_external_attendees SET event = NULL, cancelled_at = $2 WHERE id = $1`,
		cancelled, days(-91))

	i.CleanupOnce()

	emails := func(table string) []string {
		rows, err := tx.Query(t.Context(), `SELECT email FROM `+table+` WHERE workspace = $1 ORDER BY email`, ws)
		require.NoError(t, err)
		out, err := pgx.CollectRows(rows, pgx.RowTo[string])
		require.NoError(t, err)
		return out
	}
	assert.Equal(t, []string{"expired@e.co", "open@e.co"}, emails("guests_invitations"))
	assert.Equal(t, []string{"expired@e.co", "open@e.co"}, emails("guests"), "nobody is kept without an invitation")
	assert.Equal(t, []string{"deleted@e.co", "endless@e.co", "moved@e.co", "recent@e.co"},
		emails("calendars_external_attendees"))
	var left int
	require.NoError(
		t,
		tx.QueryRow(t.Context(), `SELECT COUNT(*) FROM notifications WHERE workspace = $1`, ws).Scan(&left),
	)
	assert.Equal(t, 8, left, "the notifications naming who is deleted go too, of both kinds")
	var closed bool
	require.NoError(t, tx.QueryRow(t.Context(), `SELECT cancelled_at IS NOT NULL FROM calendars_external_attendees
		WHERE email = 'deleted@e.co' AND workspace = $1`, ws).Scan(&closed))
	assert.True(t, closed, "dated, to be deleted later")
}
