package integrations_test

import (
	"crypto/sha256"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	cachestoreMocks "busypeople.tech/server/testhelpers/mocks/internals/cachestore"
	integrationsMocks "busypeople.tech/server/testhelpers/mocks/internals/integrations"
)

// publicURL is where the tests' API is reached.
const publicURL = "https://api.example"

type mocks struct {
	read              pgxmock.PgxConnIface
	write             pgxmock.PgxConnIface
	cache             *cachestoreMocks.Storer
	adminLogs         *integrationsMocks.AdminLogs
	broker            *integrationsMocks.Broker
	notifications     *integrationsMocks.Notifications
	plans             *integrationsMocks.Plans
	settings          *integrationsMocks.Settings
	users             *integrationsMocks.Users
	workspaces        *integrationsMocks.Workspaces
	workspaceSettings *integrationsMocks.WorkspaceSettings
	workHours         *integrationsMocks.WorkHours
	fetcher           *integrationsMocks.Fetcher
	pages             *integrationsMocks.Pages
	calendarEvents    *integrationsMocks.CalendarEvents
	sender            *integrationsMocks.WebhookSender
}

func getInstance(t testing.TB) (*integrations.Instance, *mocks) {
	t.Helper()
	return getInstanceAt(t, publicURL)
}

// getInstanceAt is getInstance with the API reached at apiURL.
func getInstanceAt(t testing.TB, apiURL string) (*integrations.Instance, *mocks) {
	t.Helper()
	return getInstanceWith(t, apiURL, nil)
}

// getInstanceWith is getInstanceAt keeping its values in store, the mock
// cache when nil.
func getInstanceWith(t testing.TB, apiURL string, store cachestore.Storer) (*integrations.Instance, *mocks) {
	t.Helper()
	handler, read, write := testhelpers.GetTestDB(t)
	m := &mocks{
		read:              read,
		write:             write,
		cache:             cachestoreMocks.NewStorer(t),
		adminLogs:         integrationsMocks.NewAdminLogs(t),
		broker:            integrationsMocks.NewBroker(t),
		notifications:     integrationsMocks.NewNotifications(t),
		plans:             integrationsMocks.NewPlans(t),
		settings:          integrationsMocks.NewSettings(t),
		users:             integrationsMocks.NewUsers(t),
		workspaces:        integrationsMocks.NewWorkspaces(t),
		workspaceSettings: integrationsMocks.NewWorkspaceSettings(t),
		workHours:         integrationsMocks.NewWorkHours(t),
		fetcher:           integrationsMocks.NewFetcher(t),
		pages:             integrationsMocks.NewPages(t),
		calendarEvents:    integrationsMocks.NewCalendarEvents(t),
		sender:            integrationsMocks.NewWebhookSender(t),
	}
	m.cache.On("Delete", mock.Anything, mock.MatchedBy(func(k string) bool {
		return strings.HasPrefix(k, "integrations:listening:")
	})).Return().Maybe()
	// Local integrations are off unless a test says otherwise.
	m.settings.On("GetBool", mock.Anything, integrations.SettingsCategory, integrations.SettingsAllowLocal).
		Return(false, nil).Maybe()
	if store == nil {
		store = m.cache
	}
	i := integrations.New(
		m.adminLogs,
		m.broker,
		m.notifications,
		m.plans,
		m.settings,
		m.users,
		m.workspaces,
		m.workspaceSettings,
		m.workHours,
		m.pages,
		m.calendarEvents,
		m.fetcher,
		m.sender,
		[]byte("sensitive key"),
		integrations.PublicURL(apiURL),
		store,
		handler,
		zap.NewNop(),
	)
	return i, m
}

// expectAvailable turns the three switches on in a workspace.
func (m *mocks) expectAvailable(ws types.IDV7) {
	m.settings.On("GetBool", mock.Anything, integrations.SettingsCategory, integrations.SettingsEnabled).
		Return(true, nil).Once()
	m.plans.On("Entitlements", mock.Anything, ws).Return(plans.NewEntitlements(nil), nil).Once()
	m.workspaceSettings.On("Bool", mock.Anything, ws, integrations.WorkspaceEnabled).Return(true, nil).Once()
}

// expectChanged expects an integration change published to the admins, its
// bot told about and the folder of its pages kept (not for a removal).
func (m *mocks) expectChanged(admins ...types.IDV7) {
	m.workspaces.On("TouchBot", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()
	m.pages.On("SyncFolder", mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()
	rows := pgxmock.NewRows([]string{"user"})
	for _, a := range admins {
		rows.AddRow(a)
	}
	m.write.ExpectQuery("-- name: SelectWorkspaceAdmins").WithArgs(pgxmock.AnyArg()).WillReturnRows(rows)
	m.broker.On("Publish", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(types.NewIDV7Random(), nil).Once()
}

// integrationColumns are the columns of integrations.
var integrationColumns = []string{
	"id", "workspace", "bot", "manifest_url", "handle", "manifest", "manifest_digest", "pending_manifest",
	"pending_digest", "state", "secret_hash", "secret_generation", "logo", "logo_hash", "logo_source",
	"manifest_fetched_at", "manifest_warning", "manifest_warning_at", "added_by", "added_at", "removed_at",
	"updated_at",
}

// row is an integration row of the tests.
type row struct {
	id, workspace, bot types.IDV7
	manifestURL        string
	handle             string
	manifest           integrations.Manifest
	pending            *integrations.Manifest
	state              string
	secretHash         []byte
	removedAt          any
}

// newRow is an integration set up, in place, of a manifest.
func newRow(ws types.IDV7, m integrations.Manifest) row {
	return row{
		id:          types.NewIDV7Random(),
		workspace:   ws,
		bot:         types.NewIDV7Random(),
		manifestURL: "https://bot.example/manifest.json",
		handle:      m.BaseHandle(),
		manifest:    m,
		state:       "active",
		secretHash:  hash("secret"),
	}
}

// rows is the row as pgxmock rows.
func (r row) rows() *pgxmock.Rows {
	m := r.manifest
	var pending []byte
	var pendingDigest any
	if r.pending != nil {
		pending = r.pending.JSON()
		pendingDigest = r.pending.Digest()
	}
	now := time.Now()
	return pgxmock.NewRows(integrationColumns).AddRow(
		r.id, r.workspace, r.bot, r.manifestURL, r.handle, m.JSON(), m.Digest(), pending,
		pendingDigest, r.state, r.secretHash, int32(1), nil, nil, nil,
		now, nil, nil, types.NullIDV7{}, now, r.removedAt,
		now,
	)
}

// hash is the SHA-256 kept of a token.
func hash(s string) []byte {
	sum := sha256.Sum256([]byte(s))
	return sum[:]
}

// testManifest is a valid manifest.
func testManifest() integrations.Manifest {
	return integrations.Manifest{
		Name:        "Notes bot",
		Description: integrations.LocalizedText{"en_US": "Takes notes"},
		HomepageURL: "https://bot.example",
		TermsURL:    "https://bot.example/terms",
		PrivacyURL:  "https://bot.example/privacy",
		Publisher:   integrations.Publisher{Name: "Example", Email: "bots@example.com"},
		Support:     integrations.Support{Email: "help@example.com"},
		SetupURL:    "https://bot.example/setup",
		Scopes:      []integrations.Scope{integrations.ScopeTasksRead},
		Events:      []integrations.Event{integrations.EventTaskCreated},
	}
}

// manifestArg matches a manifest stored as JSON.
type manifestArg struct {
	want integrations.Manifest
}

// Match implements pgxmock.Argument.
func (a manifestArg) Match(v any) bool {
	b, ok := v.([]byte)
	if !ok {
		return false
	}
	var got integrations.Manifest
	if json.Unmarshal(b, &got) != nil {
		return false
	}
	return got.Digest() == a.want.Digest()
}

// expectStoreEvent expects an event of an integration without a webhook
// stored, of the given type, answering its id.
func (m *mocks) expectStoreEvent(r row, event integrations.Event) types.IDV7 {
	id := types.NewIDV7Random()
	m.write.ExpectExec("-- name: LockIntegrationForEvents").WithArgs(r.id).
		WillReturnResult(pgxmock.NewResult("SELECT", 1))
	m.write.ExpectQuery("-- name: InsertIntegrationEvent").
		WithArgs(r.id, r.workspace, string(event), pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(id))
	m.expectAnnounced(r, &id)
	return id
}

// expectAnnounced expects an event stored for an integration announced to
// its realtime sockets, routed by its workspace; any event when id is nil.
func (m *mocks) expectAnnounced(r row, id *types.IDV7) {
	m.broker.On("Publish", mock.Anything, broker.ChannelChat,
		mock.MatchedBy(func(msg *messages.IntegrationEventStored) bool {
			return msg.IntegrationID == r.id && msg.WorkspaceID == r.workspace && (id == nil || msg.EventID == *id)
		}), mock.Anything, mock.Anything).
		Return(types.NewIDV7Random(), nil).Once()
}
