package guests_test

import (
	"crypto/sha256"
	"io"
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
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

// signedIn sets a link opened with the session "session".
func (l link) signedIn(t *testing.T, m *mocks) {
	t.Helper()
	l.expect(t, m)
	m.available(l.ws, true, true, true)
	hash := sha256.Sum256([]byte("session"))
	m.write.ExpectQuery("-- name: SelectGuestSession").WithArgs(hash[:], l.ws, l.guest).WillReturnRows(
		m.write.NewRows([]string{"workspace", "id", "guest", "token_hash", "created_at", "expires_at",
			"user_agent", "ip", "country", "region"}).
			AddRow(l.ws, types.NewIDV7Random(), l.guest, hash[:], time.Now(), time.Now().Add(time.Hour),
				"", nil, pgtype.Text{}, pgtype.Text{}))
	m.write.ExpectExec("-- name: OpenGuestInvitation").WithArgs(l.ws, pgxmock.AnyArg()).
		WillReturnResult(updated)
}

func TestInstance_Page(t *testing.T) {
	ctx := t.Context()
	l := newLink()

	t.Run("read", func(t *testing.T) {
		i, m := getInstance(t)
		l.signedIn(t, m)
		want := documents.GuestPage{Name: "Contract", Version: 3}
		m.documents.On("GuestPage", mock.Anything, l.ws, l.page.ID).Return(want, nil).Once()
		own := &documents.Approval{Version: 3}
		m.documents.On("GuestApproval", mock.Anything, l.ws, l.page.ID, int32(3), l.guest).Return(own, true, nil).Once()
		got, err := i.Page(ctx, "secret", "session")
		require.NoError(t, err)
		assert.Equal(t, guests.Page{GuestPage: want, CanApprove: true, Approval: own}, got)

		l.signedIn(t, m)
		m.documents.On("GuestPageVersion", mock.Anything, l.ws, l.page.ID).Return(int32(3), nil).Once()
		n, err := i.PageVersion(ctx, "secret", "session")
		require.NoError(t, err)
		assert.Equal(t, int32(3), n)
	})

	t.Run("without the session, nothing is read", func(t *testing.T) {
		for _, read := range []func(*guests.Instance) error{
			func(i *guests.Instance) error { _, err := i.Page(ctx, "secret", "other"); return err },
			func(i *guests.Instance) error { _, err := i.PageVersion(ctx, "secret", "other"); return err },
			func(i *guests.Instance) error {
				_, _, err := i.PageFile(ctx, "secret", "other", types.NewIDV7Random())
				return err
			},
		} {
			i, m := getInstance(t)
			l.expect(t, m)
			m.available(l.ws, true, true, true)
			hash := sha256.Sum256([]byte("other"))
			m.write.ExpectQuery("-- name: SelectGuestSession").WithArgs(hash[:], l.ws, l.guest).
				WillReturnError(pgx.ErrNoRows)
			require.ErrorIs(t, read(i), guests.ErrNoSuchSession)
		}
	})

	t.Run("pages off, or gone", func(t *testing.T) {
		for _, cause := range []error{documents.ErrDisabled, documents.ErrNoSuchDocument} {
			i, m := getInstance(t)
			l.signedIn(t, m)
			m.documents.On("GuestPage", mock.Anything, l.ws, l.page.ID).Return(documents.GuestPage{}, cause).Once()
			_, err := i.Page(ctx, "secret", "session")
			require.ErrorIs(t, err, guests.ErrLinkUnavailable)
		}
	})

	t.Run("its files only", func(t *testing.T) {
		id := types.NewIDV7Random()
		file := func(ws types.IDV7) *files.File {
			return files.FromDB(&repository.File{ID: id, Workspace: ws, Name: "a.png", MimeType: "image/png"})
		}
		i, m := getInstance(t)
		l.signedIn(t, m)
		m.documents.On("GuestPageHasFile", mock.Anything, l.ws, l.page.ID, id).Return(true, nil).Once()
		m.files.On("Get", mock.Anything, id).Return(file(l.ws), nil).Once()
		m.files.On("GetContent", mock.Anything, mock.Anything).Return(io.NopCloser(strings.NewReader("x")), nil).Once()
		f, body, err := i.PageFile(ctx, "secret", "session", id)
		require.NoError(t, err)
		assert.Equal(t, "a.png", f.Name())
		require.NoError(t, body.Close())

		// Not in the page: it is not even looked for.
		l.signedIn(t, m)
		m.documents.On("GuestPageHasFile", mock.Anything, l.ws, l.page.ID, id).Return(false, nil).Once()
		_, _, err = i.PageFile(ctx, "secret", "session", id)
		require.ErrorIs(t, err, guests.ErrNoSuchFile)

		// Of another workspace.
		l.signedIn(t, m)
		m.documents.On("GuestPageHasFile", mock.Anything, l.ws, l.page.ID, id).Return(true, nil).Once()
		m.files.On("Get", mock.Anything, id).Return(file(types.NewIDV7Random()), nil).Once()
		_, _, err = i.PageFile(ctx, "secret", "session", id)
		require.ErrorIs(t, err, guests.ErrNoSuchFile)
	})
}

func TestInstance_Page_CannotApprove(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*link)
		open   bool
	}{
		"invited to read":           {change: func(l *link) { l.reads = true }, open: true},
		"a read-only workspace":     {change: func(l *link) { l.state = repository.WorkspaceStateReadOnly }, open: true},
		"a page taking no approval": {change: func(*link) {}},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLink()
			c.change(&l)
			i, m := getInstance(t)
			l.signedIn(t, m)
			m.documents.On("GuestPage", mock.Anything, l.ws, l.page.ID).
				Return(documents.GuestPage{Version: 1}, nil).
				Once()
			m.documents.On("GuestApproval", mock.Anything, l.ws, l.page.ID, int32(1), l.guest).
				Return(nil, c.open, nil).Once()
			got, err := i.Page(t.Context(), "secret", "session")
			require.NoError(t, err)
			assert.False(t, got.CanApprove)
			if c.open {
				l.signedIn(t, m)
				_, err = i.ApprovePage(
					t.Context(),
					"secret",
					"session",
					1,
					repository.DocumentApprovalDecisionApproved,
					nil,
				)
				require.ErrorIs(t, err, guests.ErrCannotApprove)
			}
		})
	}
}

func TestInstance_ApprovePage(t *testing.T) {
	ctx := t.Context()
	l := newLink()

	t.Run("without a name", func(t *testing.T) {
		i, m := getInstance(t)
		l.signedIn(t, m)
		_, err := i.ApprovePage(ctx, "secret", "session", 3, repository.DocumentApprovalDecisionApproved, nil)
		require.ErrorIs(t, err, guests.ErrInvalidName)
	})

	named := l
	named.name = "Ann"
	for name, c := range map[string]struct{ cause, want error }{
		"approved":                {},
		"an older version":        {documents.ErrNotLatestVersion, guests.ErrPageChanged},
		"approvals turned off":    {documents.ErrNotAllowed, guests.ErrCannotApprove},
		"an archived project":     {projects.ErrProjectArchived, guests.ErrCannotApprove},
		"too long a note":         {documents.ErrInvalidDecision, guests.ErrInvalidNote},
		"just moved to the trash": {documents.ErrTrashed, guests.ErrLinkUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			i, m := getInstance(t)
			named.signedIn(t, m)
			m.documents.On("GuestPageVersion", mock.Anything, l.ws, l.page.ID).Return(int32(3), nil).Once()
			m.documents.On("ApproveAsGuest", mock.Anything, documents.ApproveAsGuestParams{
				Workspace: l.ws, Document: l.page.ID, Version: 3, Decision: repository.DocumentApprovalDecisionApproved,
				Guest: documents.ApprovalGuest{ID: l.guest, Name: "Ann", Email: "ann@example.com"},
			}).Return(documents.Approval{Version: 3}, c.cause).Once()
			a, err := i.ApprovePage(ctx, "secret", "session", 3, repository.DocumentApprovalDecisionApproved, new("  "))
			require.ErrorIs(t, err, c.want)
			if c.want == nil {
				assert.Equal(t, int32(3), a.Version)
			}
		})
	}

	t.Run("asking for changes tells which", func(t *testing.T) {
		i, m := getInstance(t)
		asked := repository.DocumentApprovalDecisionChangesRequested
		for _, note := range []*string{nil, new("  ")} {
			named.signedIn(t, m)
			_, err := i.ApprovePage(ctx, "secret", "session", 3, asked, note)
			require.ErrorIs(t, err, guests.ErrNoteRequired)
		}
		named.signedIn(t, m)
		m.documents.On("GuestPageVersion", mock.Anything, l.ws, l.page.ID).Return(int32(3), nil).Once()
		m.documents.On("ApproveAsGuest", mock.Anything, documents.ApproveAsGuestParams{
			Workspace: l.ws, Document: l.page.ID, Version: 3, Decision: asked, Note: new("The dates"),
			Guest: documents.ApprovalGuest{ID: l.guest, Name: "Ann", Email: "ann@example.com"},
		}).Return(documents.Approval{Version: 3, Decision: asked}, nil).Once()
		a, err := i.ApprovePage(ctx, "secret", "session", 3, asked, new(" The dates "))
		require.NoError(t, err)
		assert.Equal(t, asked, a.Decision)
	})
}
