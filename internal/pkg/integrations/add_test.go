package integrations_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

const manifestURL = "https://bot.example/manifest.json"

// expectAddable answers that a workspace may add the manifest URL, on a
// connection: integrations on, the URL not added (or removed, as r), below
// its most integrations.
func (m *mocks) expectAddable(conn pgxmock.PgxConnIface, ws types.IDV7, removed *row) {
	m.expectAvailable(ws)
	existing := pgxmock.NewRows(integrationColumns)
	if removed != nil {
		existing = removed.rows()
	}
	conn.ExpectQuery("-- name: SelectIntegrationByManifestURL").WithArgs(ws, manifestURL).WillReturnRows(existing)
	conn.ExpectQuery("-- name: CountIntegrations").WithArgs(ws).
		WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(2)))
	m.workspaceSettings.On("Int", mock.Anything, ws, integrations.WorkspaceMax).Return(int64(10), nil).Once()
}

// expectFetch answers a manifest.
func (m *mocks) expectFetch(manifest integrations.Manifest) {
	m.fetcher.On("Fetch", mock.Anything, manifestURL, false).Return(manifest.JSON(), nil).Once()
}

func Test_Instance_Preview(t *testing.T) {
	ws := types.NewIDV7Random()

	t.Run("a manifest and its digest", func(t *testing.T) {
		i, m := getInstance(t)
		m.expectAddable(m.read, ws, nil)
		m.expectFetch(testManifest())
		p, err := i.Preview(t.Context(), ws, manifestURL)
		require.NoError(t, err)
		assert.Equal(t, testManifest(), p.Manifest)
		assert.Equal(t, testManifest().Digest(), p.Digest)
	})

	t.Run("integrations off", func(t *testing.T) {
		i, m := getInstance(t)
		m.settings.On("GetBool", mock.Anything, integrations.SettingsCategory, integrations.SettingsEnabled).
			Return(false, nil).Once()
		_, err := i.Preview(t.Context(), ws, manifestURL)
		require.ErrorIs(t, err, integrations.ErrUnavailable)
	})

	t.Run("already added", func(t *testing.T) {
		i, m := getInstance(t)
		m.expectAvailable(ws)
		m.read.ExpectQuery("-- name: SelectIntegrationByManifestURL").WithArgs(ws, manifestURL).
			WillReturnRows(newRow(ws, testManifest()).rows())
		_, err := i.Preview(t.Context(), ws, manifestURL)
		require.ErrorIs(t, err, integrations.ErrAlreadyAdded)
	})

	t.Run("as many as it may", func(t *testing.T) {
		i, m := getInstance(t)
		m.expectAvailable(ws)
		m.read.ExpectQuery("-- name: SelectIntegrationByManifestURL").WithArgs(ws, manifestURL).
			WillReturnRows(pgxmock.NewRows(integrationColumns))
		m.read.ExpectQuery("-- name: CountIntegrations").WithArgs(ws).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(3)))
		m.workspaceSettings.On("Int", mock.Anything, ws, integrations.WorkspaceMax).Return(int64(3), nil).Once()
		_, err := i.Preview(t.Context(), ws, manifestURL)
		require.ErrorIs(t, err, integrations.ErrLimit)
	})

	t.Run("unreachable", func(t *testing.T) {
		i, m := getInstance(t)
		m.expectAddable(m.read, ws, nil)
		m.fetcher.On("Fetch", mock.Anything, manifestURL, false).Return(nil, errors.New("timeout")).Once()
		_, err := i.Preview(t.Context(), ws, manifestURL)
		require.ErrorIs(t, err, integrations.ErrUnreachable)
	})

	t.Run("invalid", func(t *testing.T) {
		i, m := getInstance(t)
		m.expectAddable(m.read, ws, nil)
		m.fetcher.On("Fetch", mock.Anything, manifestURL, false).Return([]byte(`{"name": "x"}`), nil).Once()
		_, err := i.Preview(t.Context(), ws, manifestURL)
		require.ErrorIs(t, err, integrations.ErrInvalidManifest)
	})

	t.Run("an http manifest URL is never fetched", func(t *testing.T) {
		i, m := getInstance(t)
		const httpURL = "http://bot.example/manifest.json"
		m.expectAvailable(ws)
		m.read.ExpectQuery("-- name: SelectIntegrationByManifestURL").WithArgs(ws, httpURL).
			WillReturnRows(pgxmock.NewRows(integrationColumns))
		m.read.ExpectQuery("-- name: CountIntegrations").WithArgs(ws).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(0)))
		m.workspaceSettings.On("Int", mock.Anything, ws, integrations.WorkspaceMax).Return(int64(10), nil).Once()
		_, err := i.Preview(t.Context(), ws, httpURL)
		var me *integrations.ManifestError
		require.ErrorAs(t, err, &me)
		assert.Equal(t, []string{"manifest_url: must be an https URL"}, me.Problems)
	})

	t.Run("an http manifest, local integrations allowed", func(t *testing.T) {
		i, m := getInstance(t)
		const httpURL = "http://localhost:8080/manifest.json"
		m.settings.ExpectedCalls = nil
		m.settings.On("GetBool", mock.Anything, integrations.SettingsCategory, integrations.SettingsAllowLocal).
			Return(true, nil)
		m.settings.On("GetBool", mock.Anything, integrations.SettingsCategory, integrations.SettingsEnabled).
			Return(true, nil).Once()
		m.plans.On("Entitlements", mock.Anything, ws).Return(plans.NewEntitlements(nil), nil).Once()
		m.workspaceSettings.On("Bool", mock.Anything, ws, integrations.WorkspaceEnabled).Return(true, nil).Once()
		m.read.ExpectQuery("-- name: SelectIntegrationByManifestURL").WithArgs(ws, httpURL).
			WillReturnRows(pgxmock.NewRows(integrationColumns))
		m.read.ExpectQuery("-- name: CountIntegrations").WithArgs(ws).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(0)))
		m.workspaceSettings.On("Int", mock.Anything, ws, integrations.WorkspaceMax).Return(int64(10), nil).Once()
		manifest := testManifest()
		manifest.SetupURL = "http://localhost:8080/setup"
		m.fetcher.On("Fetch", mock.Anything, httpURL, true).Return(manifest.JSON(), nil).Once()
		p, err := i.Preview(t.Context(), ws, httpURL)
		require.NoError(t, err)
		assert.Equal(t, "http://localhost:8080/setup", p.Manifest.SetupURL)
	})
}

func Test_Instance_Add(t *testing.T) {
	ws, admin := types.NewIDV7Random(), types.NewIDV7Random()
	params := integrations.AddParams{
		Workspace: ws, ManifestURL: manifestURL, Digest: testManifest().Digest(), Admin: admin,
	}

	t.Run("adds it with a new bot", func(t *testing.T) {
		i, m := getInstance(t)
		bot := types.NewIDV7Random()
		r := newRow(ws, testManifest())
		r.bot = bot
		r.state = "setup_pending"
		r.secretHash = nil
		r.handle = "notes-bot-2"

		m.expectAddable(m.read, ws, nil)
		m.expectFetch(testManifest())
		m.write.ExpectBegin()
		m.expectAddable(m.write, ws, nil)
		m.write.ExpectQuery("-- name: SelectIntegrationByManifestURL").WithArgs(ws, manifestURL).
			WillReturnRows(pgxmock.NewRows(integrationColumns))
		m.users.On("Create", mock.Anything, mock.MatchedBy(func(p users.CreateParams) bool {
			return p.Bot && p.Active && strings.HasSuffix(p.Email, "@"+integrations.BotEmailDomain) &&
				p.Admin != nil && *p.Admin == admin
		}), mock.Anything).Return(testhelpers.GetTestUser(t, bot), nil).Once()
		m.write.ExpectQuery("-- name: SelectIntegrationHandles").WithArgs(ws, types.IDV7{}, "notes-bot").
			WillReturnRows(pgxmock.NewRows([]string{"handle"}).AddRow("notes-bot"))
		m.write.ExpectQuery("-- name: InsertIntegration :one").
			WithArgs(ws, bot, manifestURL, "notes-bot-2", manifestArg{testManifest()}, testManifest().Digest(),
				types.NewNullIDV7FromIDV7(&admin)).
			WillReturnRows(r.rows())
		m.workspaces.On("AddBot", mock.Anything, workspaces.AddBotParams{
			Workspace: ws, User: bot, Name: "Notes bot", Actor: &admin,
		}, mock.Anything).Return(nil).Once()
		m.adminLogs.On("Create", mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Once()
		m.expectChanged(admin)
		m.write.ExpectCommit()

		in, err := i.Add(t.Context(), params)
		require.NoError(t, err)
		assert.Equal(t, r.id, in.ID)
		assert.Equal(t, bot, in.Bot)
		assert.Equal(t, "notes-bot-2", in.Handle)
		assert.False(t, in.SetUp)
		m.workspaces.AssertCalled(t, "TouchBot", mock.Anything, ws, bot, mock.Anything)
		m.pages.AssertCalled(t, "SyncFolder", mock.Anything, mock.Anything, integrations.PagesFolder{
			Workspace: ws, Integration: r.id, Bot: bot, Name: "Notes bot",
		})
	})

	t.Run("brings a removed one back, with its bot", func(t *testing.T) {
		i, m := getInstance(t)
		removed := newRow(ws, testManifest())
		removed.removedAt = time.Now()
		back := removed
		back.removedAt = nil
		back.state = "setup_pending"

		m.expectAddable(m.read, ws, &removed)
		m.expectFetch(testManifest())
		m.write.ExpectBegin()
		m.expectAddable(m.write, ws, &removed)
		m.write.ExpectQuery("-- name: SelectIntegrationByManifestURL").WithArgs(ws, manifestURL).
			WillReturnRows(removed.rows())
		m.write.ExpectQuery("-- name: SelectIntegrationHandles").WithArgs(ws, removed.id, "notes-bot").
			WillReturnRows(pgxmock.NewRows([]string{"handle"}))
		m.write.ExpectQuery("-- name: ReactivateIntegration").
			WithArgs("notes-bot", manifestArg{testManifest()}, testManifest().Digest(),
				types.NewNullIDV7FromIDV7(&admin), removed.id).
			WillReturnRows(back.rows())
		m.workspaces.On("AddBot", mock.Anything, workspaces.AddBotParams{
			Workspace: ws, User: removed.bot, Name: "Notes bot", Actor: &admin,
		}, mock.Anything).Return(nil).Once()
		m.adminLogs.On("Create", mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Once()
		m.expectChanged()
		m.write.ExpectCommit()

		in, err := i.Add(t.Context(), params)
		require.NoError(t, err)
		assert.Equal(t, removed.id, in.ID)
		assert.Equal(t, removed.bot, in.Bot)
		assert.Nil(t, in.RemovedAt)
	})

	t.Run("a manifest changed since its preview", func(t *testing.T) {
		i, m := getInstance(t)
		changed := testManifest()
		changed.Scopes = []integrations.Scope{integrations.ScopeTasksWrite}
		m.expectAddable(m.read, ws, nil)
		m.expectFetch(changed)
		_, err := i.Add(t.Context(), params)
		require.ErrorIs(t, err, integrations.ErrManifestChanged)
	})

	t.Run("added meanwhile by another admin", func(t *testing.T) {
		i, m := getInstance(t)
		m.expectAddable(m.read, ws, nil)
		m.expectFetch(testManifest())
		m.write.ExpectBegin()
		m.expectAvailable(ws)
		m.write.ExpectQuery("-- name: SelectIntegrationByManifestURL").WithArgs(ws, manifestURL).
			WillReturnRows(newRow(ws, testManifest()).rows())
		m.write.ExpectRollback()
		_, err := i.Add(t.Context(), params)
		require.ErrorIs(t, err, integrations.ErrAlreadyAdded)
	})
}
