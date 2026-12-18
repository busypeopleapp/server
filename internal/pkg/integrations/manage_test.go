package integrations_test

import (
	"errors"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/pkg/types"
)

// widerManifest asks for more than testManifest.
func widerManifest() integrations.Manifest {
	m := testManifest()
	m.Description = integrations.LocalizedText{"en_US": "Now reads chats"}
	m.Scopes = []integrations.Scope{integrations.ScopeTasksRead, integrations.ScopeChatsRead}
	m.Events = []integrations.Event{integrations.EventMessageCreated, integrations.EventTaskCreated}
	return m
}

// expectNotify expects the admins notified about an integration.
func (m *mocks) expectNotify(ws types.IDV7, kind string, admins ...types.IDV7) {
	rows := pgxmock.NewRows([]string{"user"})
	for _, a := range admins {
		rows.AddRow(a)
	}
	m.write.ExpectQuery("-- name: SelectWorkspaceAdmins").WithArgs(ws).WillReturnRows(rows)
	m.notifications.On("Notify", mock.Anything, mock.Anything, mock.MatchedBy(func(p notifications.NotifyParams) bool {
		return p.Workspace == ws && p.Kind == kind && len(p.Users) == len(admins)
	})).Return(nil, nil).Once()
}

func Test_Instance_Approve(t *testing.T) {
	ws, admin := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("applies the update", func(t *testing.T) {
		i, m := getInstance(t)
		r := newRow(ws, testManifest())
		pending := widerManifest()
		r.pending = &pending
		applied := r
		applied.manifest, applied.pending = pending, nil
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectIntegrationForUpdate").WithArgs(r.id, ws).WillReturnRows(r.rows())
		m.write.ExpectQuery("-- name: SetIntegrationManifest").
			WithArgs(manifestArg{pending}, pending.Digest(), "notes-bot", true, r.id).WillReturnRows(applied.rows())
		m.expectStoreEvent(r, integrations.EventInstallationUpdated)
		m.adminLogs.On("Create", mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Once()
		m.expectChanged(admin)
		m.write.ExpectCommit()
		in, err := i.Approve(t.Context(), ws, r.id, pending.Digest(), admin)
		require.NoError(t, err)
		assert.Equal(t, pending.Scopes, in.Manifest.Scopes)
		assert.Nil(t, in.Pending)
	})

	t.Run("no update waits", func(t *testing.T) {
		i, m := getInstance(t)
		r := newRow(ws, testManifest())
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectIntegrationForUpdate").WithArgs(r.id, ws).WillReturnRows(r.rows())
		m.write.ExpectRollback()
		_, err := i.Approve(t.Context(), ws, r.id, "d", admin)
		require.ErrorIs(t, err, integrations.ErrNoPendingUpdate)
	})

	t.Run("another update came", func(t *testing.T) {
		i, m := getInstance(t)
		r := newRow(ws, testManifest())
		pending := widerManifest()
		r.pending = &pending
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectIntegrationForUpdate").WithArgs(r.id, ws).WillReturnRows(r.rows())
		m.write.ExpectRollback()
		_, err := i.Approve(t.Context(), ws, r.id, "the one seen", admin)
		require.ErrorIs(t, err, integrations.ErrManifestChanged)
	})
}

func Test_Instance_Remove(t *testing.T) {
	ws, admin := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("removes it and its bot", func(t *testing.T) {
		i, m := getInstance(t)
		r := newRow(ws, testManifest())
		removed := r
		removed.removedAt = time.Now()
		removed.state = "setup_pending"
		removed.secretHash = nil
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectIntegrationForUpdate").WithArgs(r.id, ws).WillReturnRows(r.rows())
		m.write.ExpectExec("-- name: DeleteIntegrationTokens").WithArgs(r.id).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		m.write.ExpectQuery("-- name: RemoveIntegration").WithArgs(r.id).WillReturnRows(removed.rows())
		m.workspaces.On("RemoveMember", mock.Anything, ws, r.bot, &admin, mock.Anything).Return(nil).Once()
		last := m.expectStoreEvent(r, integrations.EventInstallationDeleted)
		m.write.ExpectExec("-- name: DropIntegrationDeliveries").WithArgs("removed", r.id, last).
			WillReturnResult(pgxmock.NewResult("UPDATE", 0))
		m.adminLogs.On("Create", mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Once()
		m.write.ExpectQuery("-- name: SelectWorkspaceAdmins").WithArgs(ws).
			WillReturnRows(pgxmock.NewRows([]string{"user"}).AddRow(admin))
		m.broker.On("Publish", mock.Anything, mock.Anything, mock.MatchedBy(func(msg *messages.IntegrationChanged) bool {
			return msg.Removed && msg.IntegrationID == r.id && msg.WorkspaceID == ws
		}), mock.Anything, mock.Anything).
			Return(types.NewIDV7Random(), nil).
			Once()
		m.write.ExpectCommit()
		require.NoError(t, i.Remove(t.Context(), ws, r.id, admin))
	})

	t.Run("not found", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectIntegrationForUpdate").WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows(integrationColumns))
		m.write.ExpectRollback()
		err := i.Remove(t.Context(), ws, types.NewIDV7Random(), admin)
		require.ErrorIs(t, err, integrations.ErrNoSuchIntegration)
	})
}

func Test_Instance_Refresh(t *testing.T) {
	ws := types.NewIDV7Random()

	// expectRefresh expects the integration read, its manifest fetched,
	// then locked and its fetch recorded.
	expectRefresh := func(m *mocks, r row, fetched integrations.Manifest, fetchErr error) {
		m.read.ExpectQuery("-- name: SelectIntegration :one").WithArgs(r.id, ws).WillReturnRows(r.rows())
		if fetchErr != nil {
			m.fetcher.On("Fetch", mock.Anything, r.manifestURL, false).Return(nil, fetchErr).Once()
		} else {
			m.fetcher.On("Fetch", mock.Anything, r.manifestURL, false).Return(fetched.JSON(), nil).Once()
		}
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectIntegrationForUpdate").WithArgs(r.id, ws).WillReturnRows(r.rows())
		m.write.ExpectQuery("-- name: SetIntegrationFetched").
			WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnRows(r.rows())
	}

	t.Run("a narrower manifest applies at once", func(t *testing.T) {
		i, m := getInstance(t)
		r := newRow(ws, widerManifest())
		fetched := testManifest()
		fetched.Name = "Notes helper"
		expectRefresh(m, r, fetched, nil)
		m.write.ExpectQuery("-- name: SelectIntegrationHandles").WithArgs(ws, r.id, "notes-helper").
			WillReturnRows(pgxmock.NewRows([]string{"handle"}))
		applied := r
		applied.manifest, applied.handle = fetched, "notes-helper"
		m.write.ExpectQuery("-- name: SetIntegrationManifest").
			WithArgs(manifestArg{fetched}, fetched.Digest(), "notes-helper", true, r.id).WillReturnRows(applied.rows())
		m.workspaces.On("RenameBot", mock.Anything, ws, r.bot, "Notes helper", mock.Anything).Return(nil).Once()
		m.expectStoreEvent(r, integrations.EventInstallationUpdated)
		m.expectChanged()
		m.write.ExpectCommit()
		m.read.ExpectQuery("-- name: SelectIntegrationByID").WithArgs(r.id).WillReturnRows(applied.rows())
		require.NoError(t, i.Refresh(t.Context(), ws, r.id))
	})

	t.Run("changed terms notify the admins", func(t *testing.T) {
		i, m := getInstance(t)
		admin := types.NewIDV7Random()
		r := newRow(ws, testManifest())
		fetched := testManifest()
		fetched.PrivacyURL = "https://bot.example/privacy-v2"
		expectRefresh(m, r, fetched, nil)
		applied := r
		applied.manifest = fetched
		m.write.ExpectQuery("-- name: SetIntegrationManifest").
			WithArgs(manifestArg{fetched}, fetched.Digest(), "notes-bot", true, r.id).WillReturnRows(applied.rows())
		m.expectNotify(ws, integrations.NotificationTermsChanged, admin)
		m.expectChanged(admin)
		m.write.ExpectCommit()
		m.read.ExpectQuery("-- name: SelectIntegrationByID").WithArgs(r.id).WillReturnRows(applied.rows())
		require.NoError(t, i.Refresh(t.Context(), ws, r.id))
	})

	t.Run("terms the approved manifest lacked notify nothing", func(t *testing.T) {
		i, m := getInstance(t)
		legacy := testManifest()
		legacy.TermsURL, legacy.PrivacyURL, legacy.Publisher = "", "", integrations.Publisher{}
		r := newRow(ws, legacy)
		fetched := testManifest()
		expectRefresh(m, r, fetched, nil)
		applied := r
		applied.manifest = fetched
		m.write.ExpectQuery("-- name: SetIntegrationManifest").
			WithArgs(manifestArg{fetched}, fetched.Digest(), "notes-bot", true, r.id).WillReturnRows(applied.rows())
		m.expectChanged()
		m.write.ExpectCommit()
		m.read.ExpectQuery("-- name: SelectIntegrationByID").WithArgs(r.id).WillReturnRows(applied.rows())
		require.NoError(t, i.Refresh(t.Context(), ws, r.id))
	})

	t.Run("an invalid manifest warns the admins, keeping the approved one", func(t *testing.T) {
		i, m := getInstance(t)
		r := newRow(ws, testManifest())
		fetched := testManifest()
		fetched.TermsURL = ""
		expectRefresh(m, r, fetched, nil)
		m.expectNotify(ws, integrations.NotificationManifestWarning)
		m.expectChanged()
		m.write.ExpectCommit()
		require.NoError(t, i.Refresh(t.Context(), ws, r.id))
	})

	t.Run("a wider manifest waits, the rest applies", func(t *testing.T) {
		i, m := getInstance(t)
		admin := types.NewIDV7Random()
		r := newRow(ws, testManifest())
		fetched := widerManifest()
		narrowed := testManifest()
		narrowed.Description = fetched.Description
		expectRefresh(m, r, fetched, nil)
		applied := r
		applied.manifest = narrowed
		m.write.ExpectQuery("-- name: SetIntegrationManifest").
			WithArgs(manifestArg{narrowed}, narrowed.Digest(), "notes-bot", false, r.id).WillReturnRows(applied.rows())
		m.write.ExpectQuery("-- name: SetIntegrationPending").
			WithArgs(manifestArg{fetched}, db.FromString(fetched.Digest()), r.id).WillReturnRows(applied.rows())
		m.expectNotify(ws, integrations.NotificationUpdatePending, admin)
		m.expectChanged(admin)
		m.write.ExpectCommit()
		m.read.ExpectQuery("-- name: SelectIntegrationByID").WithArgs(r.id).WillReturnRows(applied.rows())
		require.NoError(t, i.Refresh(t.Context(), ws, r.id))
	})

	t.Run("the same wider manifest notifies once", func(t *testing.T) {
		i, m := getInstance(t)
		r := newRow(ws, testManifest())
		fetched := widerManifest()
		r.pending = &fetched
		narrowed := testManifest()
		narrowed.Description = fetched.Description
		expectRefresh(m, r, fetched, nil)
		m.write.ExpectQuery("-- name: SetIntegrationManifest").
			WithArgs(manifestArg{narrowed}, narrowed.Digest(), "notes-bot", false, r.id).WillReturnRows(r.rows())
		m.expectChanged()
		m.write.ExpectCommit()
		m.read.ExpectQuery("-- name: SelectIntegrationByID").WithArgs(r.id).WillReturnRows(r.rows())
		require.NoError(t, i.Refresh(t.Context(), ws, r.id))
	})

	t.Run("an unreachable manifest warns the admins, keeping the approved one", func(t *testing.T) {
		i, m := getInstance(t)
		r := newRow(ws, testManifest())
		expectRefresh(m, r, integrations.Manifest{}, errors.New("timeout"))
		m.expectNotify(ws, integrations.NotificationManifestWarning)
		m.expectChanged()
		m.write.ExpectCommit()
		require.NoError(t, i.Refresh(t.Context(), ws, r.id))
	})

	t.Run("the same manifest changes nothing", func(t *testing.T) {
		i, m := getInstance(t)
		r := newRow(ws, testManifest())
		expectRefresh(m, r, testManifest(), nil)
		m.write.ExpectCommit()
		m.read.ExpectQuery("-- name: SelectIntegrationByID").WithArgs(r.id).WillReturnRows(r.rows())
		require.NoError(t, i.Refresh(t.Context(), ws, r.id))
	})
}
