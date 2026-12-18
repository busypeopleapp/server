package guests_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/pkg/types"
)

var invitationColumns = []string{
	"workspace", "id", "email", "name", "document", "can_approve", "token_hash", "invited_by", "created_at",
	"expires_at", "opened_at", "revoked_at", "call", "event",
}

func addInvitation(rows *pgxmock.Rows, ws, id, page, by types.IDV7, expires time.Time) *pgxmock.Rows {
	return rows.AddRow(
		ws,
		id,
		"ann@example.com",
		"",
		types.NewNullIDV7FromIDV7(&page),
		true,
		[]byte("hash"),
		types.NewNullIDV7FromIDV7(&by),
		time.Now(),
		expires,
		pgtype.Timestamptz{},
		pgtype.Timestamptz{},
		types.NullIDV7{},
		types.NullIDV7{},
	)
}

func TestInvitation_State(t *testing.T) {
	now := time.Now()
	later, before := now.Add(time.Hour), now.Add(-time.Hour)
	for want, v := range map[guests.State]guests.Invitation{
		guests.StatePending:  {ExpiresAt: later},
		guests.StateAccepted: {ExpiresAt: later, OpenedAt: &before},
		guests.StateExpired:  {ExpiresAt: before, OpenedAt: &before},
		guests.StateRevoked:  {ExpiresAt: before, RevokedAt: &before},
	} {
		assert.Equal(t, want, v.State())
	}
}

func TestInstance_Availability(t *testing.T) {
	ws := types.NewIDV7Random()
	for _, c := range []struct {
		instance, plan, workspace bool
		by                        guests.StoppedBy
	}{
		{false, true, true, guests.StoppedByInstance},
		{true, false, true, guests.StoppedByPlan},
		{true, true, false, guests.StoppedByWorkspace},
	} {
		i, m := getInstance(t)
		m.available(ws, c.instance, c.plan, c.workspace)
		err := i.Availability(t.Context(), ws)
		var off *guests.UnavailableError
		require.ErrorAs(t, err, &off)
		require.ErrorIs(t, err, guests.ErrUnavailable)
		assert.Equal(t, c.by, off.By)
		assert.Contains(t, err.Error(), string(c.by))
	}
	i, m := getInstance(t)
	m.available(ws, true, true, true)
	require.NoError(t, i.Availability(t.Context(), ws))
}

func TestInstance_InviteToPage_Refused(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	viewer := documents.Viewer{User: me}
	page := documents.Document{ID: types.NewIDV7Random(), Workspace: ws, Profile: documents.ProfilePage}
	trashed, description := page, page
	trashed.TrashedAt = new(time.Now())
	description.Profile = documents.Profile("task")
	many := make([]string, 0, guests.MaxInvites+1)
	for n := range guests.MaxInvites + 1 {
		many = append(many, strings.Repeat("a", n+1)+"@e.co")
	}

	for name, c := range map[string]struct {
		page   documents.Document
		access error
		off    bool
		emails []string
		want   error
	}{
		"a page they do not manage": {page: page, access: documents.ErrForbidden, want: documents.ErrForbidden},
		"a project's description":   {page: description, want: documents.ErrNoSuchDocument},
		"a page in the trash":       {page: trashed, want: documents.ErrTrashed},
		"guest access off":          {page: page, off: true, want: guests.ErrUnavailable},
		"nobody":                    {page: page, want: guests.ErrInvalidInvites},
		"too many people at once":   {page: page, emails: many, want: guests.ErrInvalidInvites},
	} {
		t.Run(name, func(t *testing.T) {
			i, m := getInstance(t)
			m.manages(ws, c.page, always(c.access))
			m.available(ws, !c.off, true, true)
			m.inviting(t, ws, me)
			_, err := i.InviteToPage(t.Context(), ws, c.page.ID, viewer, c.emails, true)
			require.ErrorIs(t, err, c.want)
		})
	}

	t.Run("a member's address, named", func(t *testing.T) {
		i, m := getInstance(t)
		m.manages(ws, page, always(nil))
		m.available(ws, true, true, true)
		m.inviting(t, ws, me)
		_, err := i.InviteToPage(
			t.Context(),
			ws,
			page.ID,
			viewer,
			[]string{"ann@example.com", "Member@example.com"},
			true,
		)
		var members *guests.MembersError
		require.ErrorAs(t, err, &members)
		assert.Equal(t, []string{"member@example.com"}, members.Addresses)
	})

	t.Run("without mailing", func(t *testing.T) {
		i, m := getInstance(t)
		m.manages(ws, page, always(nil))
		m.available(ws, true, true, true)
		m.mailing.On("Enabled", mock.Anything).Return(false).Once()
		_, err := i.InviteToPage(t.Context(), ws, page.ID, viewer, []string{"ann@example.com"}, true)
		require.ErrorIs(t, err, guests.ErrNoMailing)
	})
}

func TestInstance_PageInvitations_LostAccess(t *testing.T) {
	ws, me, gone := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	page := documents.Document{ID: types.NewIDV7Random(), Workspace: ws, Profile: documents.ProfilePage}
	later := time.Now().Add(time.Hour)
	lost := types.NewIDV7Random()
	run := func(t *testing.T, access error, revoked bool) {
		t.Helper()
		i, m := getInstance(t)
		m.manages(ws, page, func(u types.IDV7) error {
			if u == gone {
				return access
			}
			return nil
		})
		m.workspaces.On("IsMember", mock.Anything, ws, mock.Anything).Return(true, nil).Maybe()
		m.workspaces.On("IsMember", mock.Anything, ws, mock.Anything, mock.Anything).Return(true, nil).Maybe()
		m.workspaces.On("IsAdmin", mock.Anything, ws, mock.Anything).Return(false, nil).Maybe()
		m.workspaces.On("IsAdmin", mock.Anything, ws, mock.Anything, mock.Anything).Return(false, nil).Maybe()
		rows := addInvitation(m.read.NewRows(invitationColumns), ws, types.NewIDV7Random(), page.ID, me, later)
		rows = addInvitation(rows, ws, lost, page.ID, gone, later)
		// Expired: nothing left to revoke, so nothing is checked.
		rows = addInvitation(rows, ws, types.NewIDV7Random(), page.ID, gone, time.Now().Add(-time.Hour))
		m.read.ExpectQuery("-- name: SelectDocumentGuestInvitations").WithArgs(ws, page.ID).WillReturnRows(rows)
		if revoked {
			m.write.ExpectBegin()
			m.write.ExpectRollback()
			m.write.ExpectQuery("-- name: RevokeGuestInvitations").
				WithArgs(ws, []types.IDV7{lost}, types.NullIDV7{}, types.NullIDV7{}).
				WillReturnRows(m.write.NewRows([]string{"guest", "call", "event"}).
					AddRow(types.NewIDV7Random(), types.NullIDV7{}, types.NullIDV7{}))
		}
		list, err := i.PageInvitations(t.Context(), ws, page.ID, documents.Viewer{User: me})
		require.NoError(t, err)
		require.Len(t, list, 3)
		assert.Equal(t, guests.StatePending, list[0].State())
		want := guests.StatePending
		if revoked {
			want = guests.StateRevoked
		}
		assert.Equal(t, want, list[1].State())
		assert.Equal(t, guests.StateExpired, list[2].State())
	}
	t.Run("no longer manages it", func(t *testing.T) { run(t, documents.ErrForbidden, true) })
	t.Run("pages turned off for now", func(t *testing.T) { run(t, documents.ErrDisabled, false) })

	t.Run("a failed check revokes nothing", func(t *testing.T) {
		i, m := getInstance(t)
		m.manages(ws, page, always(nil))
		m.workspaces.On("IsMember", mock.Anything, ws, gone).Return(false, errors.New("boom")).Once()
		m.read.ExpectQuery("-- name: SelectDocumentGuestInvitations").WithArgs(ws, page.ID).
			WillReturnRows(addInvitation(m.read.NewRows(invitationColumns), ws, lost, page.ID, gone, later))
		_, err := i.PageInvitations(t.Context(), ws, page.ID, documents.Viewer{User: me})
		require.Error(t, err)
	})
}

func TestInstance_Invitations_InvalidState(t *testing.T) {
	i, _ := getInstance(t)
	_, _, err := i.Invitations(t.Context(), guests.InvitationsParams{Workspace: types.NewIDV7Random(), State: "gone"})
	require.ErrorIs(t, err, guests.ErrInvalidState)
}
