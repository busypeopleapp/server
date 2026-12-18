package oauth_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	cachestoreMocks "busypeople.tech/server/testhelpers/mocks/internals/cachestore"
	oauthMocks "busypeople.tech/server/testhelpers/mocks/internals/oauth"
	workspacesMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

// The resource the tests authorize: a notes server, at `/notes/<slug>`.
const (
	notes        = "notes"
	notesRead    = oauth.Scope("notes:read")
	notesWrite   = oauth.Scope("notes:write")
	notesFeature = plans.Feature("notes")
	notesEnabled = workspacesettings.Key("notes.enabled")
	// verifier is a PKCE code verifier, of [challenge].
	verifier = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
)

var challenge = func() string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}()

type mocks struct {
	read              pgxmock.PgxConnIface
	write             pgxmock.PgxConnIface
	cache             *cachestoreMocks.Storer
	fetcher           *oauthMocks.Fetcher
	plans             *oauthMocks.Plans
	settings          *oauthMocks.Settings
	users             *oauthMocks.Users
	workspaces        *oauthMocks.Workspaces
	workspaceSettings *oauthMocks.WorkspaceSettings
}

func getInstance(t testing.TB) (*oauth.Instance, *mocks) {
	t.Helper()
	return getInstanceWith(t, nil)
}

// getInstanceWith is getInstance with a fetcher of its own, the mock's
// when nil.
func getInstanceWith(t testing.TB, fetcher oauth.Fetcher) (*oauth.Instance, *mocks) {
	t.Helper()
	handler, read, write := testhelpers.GetTestDB(t)
	m := &mocks{
		read:              read,
		write:             write,
		cache:             cachestoreMocks.NewStorer(t),
		fetcher:           oauthMocks.NewFetcher(t),
		plans:             oauthMocks.NewPlans(t),
		settings:          oauthMocks.NewSettings(t),
		users:             oauthMocks.NewUsers(t),
		workspaces:        oauthMocks.NewWorkspaces(t),
		workspaceSettings: oauthMocks.NewWorkspaceSettings(t),
	}
	if fetcher == nil {
		fetcher = m.fetcher
	}
	i := oauth.New(
		m.plans, m.settings, m.users, m.workspaces, m.workspaceSettings, fetcher, m.cache, handler, zap.NewNop(),
	)
	return i, m
}

// codeLifetime is how long the cache keeps an authorization code.
const codeLifetime = 5 * time.Minute

// entry is what the code put in the cache: its key, and its value as
// JSON, to give back to a later Get.
type entry struct {
	key   string
	value []byte
}

// expectSet expects a value set under a key prefix, kept ttl, and records
// it.
func (m *mocks) expectSet(t testing.TB, prefix string, ttl time.Duration) *entry {
	t.Helper()
	e := &entry{}
	m.cache.On("Set", mock.Anything, mock.MatchedBy(func(k string) bool { return strings.HasPrefix(k, prefix) }),
		mock.Anything, ttl).
		Run(func(args mock.Arguments) {
			e.key = args.String(1)
			var err error
			e.value, err = json.Marshal(args.Get(2))
			require.NoError(t, err)
		}).
		Return(nil).Once()
	return e
}

// expectGet answers an entry set before.
func (m *mocks) expectGet(t testing.TB, e *entry) {
	t.Helper()
	m.cache.On("Get", mock.Anything, mock.MatchedBy(func(k string) bool { return k == e.key }), mock.Anything).
		Run(func(args mock.Arguments) { require.NoError(t, json.Unmarshal(e.value, args.Get(2))) }).
		Return(nil).Once()
}

// expectMissing answers that no key with a prefix is set.
func (m *mocks) expectMissing(prefix string) {
	m.cache.On("Get", mock.Anything, mock.MatchedBy(func(k string) bool { return strings.HasPrefix(k, prefix) }),
		mock.Anything).
		Return(cachestore.ErrNoSuchKey).Once()
}

// expectIncr answers the count of a counter next to an entry.
func (m *mocks) expectIncr(e *entry, suffix string, ttl time.Duration, n int64) {
	m.cache.On("Incr", mock.Anything, mock.MatchedBy(func(k string) bool { return k == e.key+suffix }), ttl).
		Return(n).Once()
}

// expectDelete expects an entry deleted.
func (m *mocks) expectDelete(e *entry) {
	m.cache.On("Delete", mock.Anything, mock.MatchedBy(func(k string) bool { return k == e.key })).Return().Once()
}

// expectAvailable makes the notes resource available (or not) in a
// workspace, by its plan and its setting.
func (m *mocks) expectAvailable(ws types.IDV7, enabled bool) {
	m.plans.On("Entitlements", mock.Anything, ws).Return(plans.NewEntitlements(nil), nil).Once()
	m.workspaceSettings.On("Bool", mock.Anything, ws, notesEnabled).Return(enabled, nil).Once()
}

// expectMember makes a user an active member of a workspace in a state
// (active without one).
func (m *mocks) expectMember(t testing.TB, ws, user types.IDV7, state ...repository.WorkspaceState) {
	t.Helper()
	m.users.On("Get", mock.Anything, user).Return(testhelpers.GetTestUser(t, user), nil).Once()
	m.workspaces.On("IsMember", mock.Anything, ws, user).Return(true, nil).Once()
	w := workspacesMocks.NewWorkspace(t)
	w.On("State").Return(append(state, repository.WorkspaceStateActive)[0]).Maybe()
	m.workspaces.On("Get", mock.Anything, ws).Return(w, nil).Once()
}

// expectLifetimes answers the token lifetimes.
func (m *mocks) expectLifetimes() {
	m.settings.On("GetDuration", mock.Anything, oauth.SettingsCategory, oauth.SettingsAccessTokenLifetime).
		Return(time.Hour, nil).Once()
	m.settings.On("GetDuration", mock.Anything, oauth.SettingsCategory, oauth.SettingsRefreshTokenLifetime).
		Return(30*24*time.Hour, nil).Once()
}

// clientColumns are the columns of oauth_clients.
var clientColumns = []string{
	"id", "client_id", "metadata_document", "auth_method", "secret_hash", "name", "uri", "logo_uri",
	"redirect_uris", "fetched_at", "created_at",
}

// logoStateColumns are the columns of SelectOAuthClientLogoState, and the
// logo columns of SelectOAuthGrants.
var logoStateColumns = []string{"logo_source", "logo_hash", "logo_fetched_at"}

// grantColumns are the columns of oauth_grants.
var grantColumns = []string{
	"id", "client", "user", "workspace", "resource", "scopes", "created_at", "updated_at", "last_used_at",
}

// tokenColumns are the columns of oauth_tokens.
var tokenColumns = []string{"id", "grant", "kind", "token_hash", "scopes", "expires_at", "used_at", "created_at"}

func init() {
	if err := oauth.RegisterResource(oauth.ResourceSpec{
		Name:    notes,
		Path:    "/notes",
		Scopes:  []oauth.Scope{notesRead, notesWrite},
		Feature: notesFeature,
		Setting: notesEnabled,
	}); err != nil {
		panic(err)
	}
}
