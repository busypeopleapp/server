package guests_test

import (
	"crypto/sha256"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

// updated is a row changed.
var updated = pgxmock.NewResult("UPDATE", 1)

var codeColumns = []string{"workspace", "guest", "code_hash", "attempts", "sent_at", "expires_at", "day", "sent"}

// link is an invitation link, as the database has it.
type link struct {
	ws, guest, inviter types.IDV7
	page               documents.Document
	expires            time.Time
	trashed            bool
	// reads tells they were invited to read only.
	reads bool
	// name is the one they gave.
	name  string
	state repository.WorkspaceState
}

func newLink() link {
	ws := types.NewIDV7Random()
	return link{
		ws: ws, guest: types.NewIDV7Random(), inviter: types.NewIDV7Random(), expires: time.Now().Add(time.Hour),
		page:  documents.Document{ID: types.NewIDV7Random(), Workspace: ws, Profile: documents.ProfilePage},
		state: repository.WorkspaceStateActive,
	}
}

// expect sets what opening the link of token "secret" reads.
func (l link) expect(t *testing.T, m *mocks) {
	t.Helper()
	hash := sha256.Sum256([]byte("secret"))
	columns := append(append([]string{}, invitationColumns...),
		"workspace", "id", "email", "name", "created_at", "trashed", "call_ended_at")
	m.write.ExpectQuery("-- name: SelectGuestLink").WithArgs(hash[:]).WillReturnRows(
		m.write.NewRows(columns).AddRow(l.ws, types.NewIDV7Random(), "ann@example.com", l.name,
			types.NewNullIDV7FromIDV7(&l.page.ID),
			!l.reads, hash[:], types.NewNullIDV7FromIDV7(&l.inviter), time.Now(), l.expires, pgtype.Timestamptz{},
			pgtype.Timestamptz{}, types.NullIDV7{}, types.NullIDV7{}, l.ws, l.guest, "ann@example.com", l.name, time.Now(), l.trashed,
			pgtype.Timestamptz{}),
	)
	m.manages(l.ws, l.page, always(nil))
	m.workspaces.On("IsMember", mock.Anything, l.ws, l.inviter).Return(true, nil).Maybe()
	m.workspaces.On("IsAdmin", mock.Anything, l.ws, l.inviter).Return(false, nil).Maybe()
	w := wsMocks.NewWorkspace(t)
	w.On("ID").Return(l.ws).Maybe()
	w.On("Name").Return("Acme").Maybe()
	w.On("State").Return(l.state).Maybe()
	m.workspaces.On("Get", mock.Anything, l.ws).Return(w, nil).Maybe()
}

func TestInstance_OpenLink_Refused(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*link)
		off    bool
		want   error
	}{
		"expired":             {change: func(l *link) { l.expires = time.Now().Add(-time.Hour) }, want: guests.ErrInvitationExpired},
		"a page in the trash": {change: func(l *link) { l.trashed = true }, want: guests.ErrLinkUnavailable},
		"a locked workspace": {
			change: func(l *link) { l.state = repository.WorkspaceStateLocked }, want: guests.ErrLinkUnavailable,
		},
		"guest access off": {change: func(*link) {}, off: true, want: guests.ErrUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLink()
			c.change(&l)
			i, m := getInstance(t)
			l.expect(t, m)
			m.available(l.ws, !c.off, true, true)
			_, err := i.OpenLink(t.Context(), "secret")
			require.ErrorIs(t, err, c.want)
		})
	}

	t.Run("unknown", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectQuery("-- name: SelectGuestLink").WithArgs(pgxmock.AnyArg()).WillReturnError(pgx.ErrNoRows)
		_, err := i.OpenLink(t.Context(), "secret")
		require.ErrorIs(t, err, guests.ErrNoSuchLink)
	})
}

func TestInstance_NewSession_Codes(t *testing.T) {
	now := time.Now()
	row := func(m *mocks, l link, hash []byte, attempts int32, expires time.Time) *pgxmock.Rows {
		return m.write.NewRows(codeColumns).AddRow(l.ws, l.guest, hash, attempts, now, expires,
			pgtype.Date{Time: now, Valid: true}, int32(1))
	}
	other := []byte(strings.Repeat("x", sha256.Size))
	run := func(t *testing.T, expect func(*mocks, link)) error {
		t.Helper()
		l := newLink()
		i, m := getInstance(t)
		l.expect(t, m)
		m.available(l.ws, true, true, true)
		expect(m, l)
		_, _, err := i.NewSession(t.Context(), "secret", "123456", guests.Device{})
		return err
	}
	none := func(m *mocks) {
		m.write.ExpectQuery("-- name: TryGuestCode").WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnError(pgx.ErrNoRows)
	}

	t.Run("wrong", func(t *testing.T) {
		checked := testhelpers.WatchMetric(t, "bp_guests_invitations_codes_checked_total", "result", "invalid")
		err := run(t, func(m *mocks, l link) {
			m.write.ExpectQuery("-- name: TryGuestCode").WithArgs(l.ws, l.guest, int32(guests.CodeAttempts)).
				WillReturnRows(row(m, l, other, 2, now.Add(time.Minute)))
		})
		var invalid *guests.InvalidCodeError
		require.ErrorAs(t, err, &invalid)
		assert.Equal(t, guests.CodeAttempts-2, invalid.AttemptsLeft)
		checked(1)
	})
	t.Run("wrong, the last try", func(t *testing.T) {
		require.ErrorIs(t, run(t, func(m *mocks, l link) {
			m.write.ExpectQuery("-- name: TryGuestCode").WithArgs(l.ws, l.guest, int32(guests.CodeAttempts)).
				WillReturnRows(row(m, l, other, guests.CodeAttempts, now.Add(time.Minute)))
		}), guests.ErrTooManyAttempts)
	})
	for name, c := range map[string]struct {
		hash    []byte
		expires time.Time
		want    error
	}{
		"tried too many times": {other, now.Add(time.Minute), guests.ErrTooManyAttempts},
		"used":                 {nil, now.Add(time.Minute), guests.ErrCodeExpired},
		"expired":              {other, now.Add(-time.Minute), guests.ErrCodeExpired},
	} {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, run(t, func(m *mocks, l link) {
				none(m)
				m.write.ExpectQuery("-- name: SelectGuestCode").WithArgs(l.ws, l.guest).
					WillReturnRows(row(m, l, c.hash, guests.CodeAttempts, c.expires))
			}), c.want)
		})
	}
}

func TestInstance_SendCode_NoMailing(t *testing.T) {
	l := newLink()
	i, m := getInstance(t)
	l.expect(t, m)
	m.available(l.ws, true, true, true)
	m.mailing.On("Enabled", mock.Anything).Return(false).Once()
	require.ErrorIs(t, i.SendCode(t.Context(), "secret", i18n.DefaultLocale), guests.ErrNoMailing)
}

func TestInstance_SetName_Invalid(t *testing.T) {
	i, _ := getInstance(t)
	for _, name := range []string{"", "  ", strings.Repeat("é", guests.MaxNameLength+1), "Ann\nBob", "Ann\u202eboB"} {
		_, err := i.SetName(t.Context(), "secret", "session", name)
		require.ErrorIs(t, err, guests.ErrInvalidName, name)
	}
}

func TestMaskEmail(t *testing.T) {
	for in, want := range map[string]string{
		"ann@example.com": "a***@example.com", "é@example.com": "é***@example.com", "nothing": "***", "@e.co": "***",
	} {
		assert.Equal(t, want, guests.MaskEmail(in))
	}
}
