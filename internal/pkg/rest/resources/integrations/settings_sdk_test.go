package integrations_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	module "busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/oauthserver"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/rest"
	authMiddleware "busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resources/integrations"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	moduleMocks "busypeople.tech/server/testhelpers/mocks/internals/integrations"
	authMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/middlewares/auth"
	workspaceMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/middlewares/workspace"
	workspacesMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

// instanceSettings are the settings of a development instance: everything
// is on, local integrations included.
type instanceSettings struct{}

func (instanceSettings) GetBool(context.Context, settings.Key, settings.Key, ...bool) (bool, error) {
	return true, nil
}

func (instanceSettings) GetInt64(context.Context, settings.Key, settings.Key, ...bool) (int64, error) {
	return 1000, nil
}

func (instanceSettings) GetString(context.Context, settings.Key, settings.Key, ...bool) (string, error) {
	return "busy.test", nil
}

func (instanceSettings) GetUint16(context.Context, settings.Key, settings.Key, ...bool) (uint16, error) {
	return 1000, nil
}

// syncBuffer is a buffer the server and the bot write to at once.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// sdkWorld is a bot of the SDK, and the server's own routes, tokens and
// SQL, in a transaction: one request at a time.
type sdkWorld struct {
	tx        pgx.Tx
	api       *httptest.Server
	bot       *httptest.Server
	workspace types.IDV7
	// admin is a workspace admin, and member one who is not.
	admin, member types.IDV7
	opened        []integration.Settings
	// module is the server's integrations, and installFailure what the bot
	// answers once it exchanged a setup code.
	module         *module.Instance
	installFailure error
	// logs are the server's and the bot's.
	logs syncBuffer
}

func newSDKWorld(t *testing.T) *sdkWorld {
	t.Helper()
	w := &sdkWorld{tx: testhelpers.RealDBTx(t), workspace: types.NewIDV7Random()}
	w.exec(t, `INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Acme', $2)`, w.workspace, w.workspace.String())
	w.exec(t, `INSERT INTO workspaces_settings (workspace, key, value) VALUES ($1, $2, 'true')`,
		w.workspace, string(module.WorkspaceEnabled))
	w.admin, w.member = w.addMember(t, "Alice", true), w.addMember(t, "Bob", false)
	w.api = httptest.NewUnstartedServer(nil)
	w.api.Start()
	t.Cleanup(w.api.Close)
	w.api.Config.Handler = w.routes(t)
	w.startBot(t)
	return w
}

func (w *sdkWorld) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	_, err := w.tx.Exec(t.Context(), sql, args...)
	require.NoError(t, err)
}

func (w *sdkWorld) addMember(t *testing.T, name string, admin bool) types.IDV7 {
	t.Helper()
	id := types.NewIDV7Random()
	w.exec(t, `INSERT INTO users (id, email, instance_admin, active, locale, time_zone)
		VALUES ($1, $2, FALSE, TRUE, 'fr_FR', 'Europe/Paris')`, id, id.String()+"@busy.test")
	w.exec(t, `INSERT INTO users_names ("user", workspace, first_name, last_name) VALUES ($1, $2, $3, 'Martin')`,
		id, w.workspace, name)
	w.exec(t, `INSERT INTO users_workspaces ("user", workspace, active, is_admin) VALUES ($1, $2, TRUE, $3)`,
		id, w.workspace, admin)
	return id
}

// routes are the server's routes of integrations and its token endpoint,
// behind its authentication. A session's token is its user's id between
// dots.
func (w *sdkWorld) routes(t *testing.T) http.Handler {
	t.Helper()
	logger := zap.New(zapcore.NewCore(zapcore.NewJSONEncoder(zap.NewDevelopmentEncoderConfig()),
		zapcore.AddSync(&w.logs), zapcore.DebugLevel))
	handler, store := db.NewDB(w.tx, w.tx), testhelpers.NewMemoryStore()
	cfg := rest.Config{PublicURL: w.api.URL}

	logs, broker := moduleMocks.NewAdminLogs(t), moduleMocks.NewBroker(t)
	logs.EXPECT().Create(mock.Anything, mock.Anything, mock.Anything).Return(&adminlogs.AdminLog{}, nil).Maybe()
	broker.EXPECT().Publish(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(types.NewIDV7Random(), nil).Maybe()
	broker.EXPECT().Publish(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(types.NewIDV7Random(), nil).Maybe()
	entitlements := moduleMocks.NewPlans(t)
	entitlements.EXPECT().Entitlements(mock.Anything, w.workspace).Return(plans.NewEntitlements(nil), nil).Maybe()
	pages := moduleMocks.NewPages(t)
	pages.EXPECT().SyncFolder(mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()

	wsSettings := workspacesettings.New(logs, broker, instanceSettings{}, entitlements, handler, store, logger)
	ws := workspaces.New(
		logs, broker, workspacesMocks.NewPlans(t), instanceSettings{}, wsSettings, store, handler, logger,
	)
	accounts := users.New(logs, broker, store, handler, logger)
	hours := workhours.New(wsSettings, ws, logs, handler, store, logger)
	in := module.New(
		logs, broker, moduleMocks.NewNotifications(t), entitlements, instanceSettings{}, accounts, ws, wsSettings,
		hours, pages, moduleMocks.NewCalendarEvents(t),
		module.NewManifestFetcher(oauth.NewHTTPFetcher(), oauth.NewLocalHTTPFetcher()),
		module.NewHTTPWebhookSender(nil), settings.SensitiveKey(strings.Repeat("k", 32)),
		module.PublicURL(w.api.URL), store, handler, logger,
	)

	w.module = in

	server := rest.New(nil, nil, nil, nil, nil, nil, nil, nil, cfg, logger)
	resources := integrations.New(in, cfg, logger)
	resources.RegisterPublicRoutes(server)
	resources.RegisterAdminRoutes(server)

	auth, mfa := authMocks.NewAuth(t), workspaceMocks.NewMFA(t)
	auth.EXPECT().ParseToken(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, token string) (*repository.Session, error) {
			user, err := types.NewIDV7(strings.Trim(token, "."))
			return &repository.Session{
				ID:        types.NewIDV7Random(),
				User:      user,
				Workspace: types.NewNullIDV7FromIDV7(&w.workspace),
			}, err
		}).Maybe()
	mfa.EXPECT().Required(mock.Anything, w.workspace).Return(false, nil).Maybe()
	authenticated := authMiddleware.New(auth, accounts, in, authMocks.NewMFA(t), logger)
	inWorkspace := workspace.New(ws, wsSettings, mfa, workspaceMocks.NewConnections(t), nil, logger)

	mux := http.NewServeMux()
	mux.Handle("/", authenticated.Middleware(inWorkspace.Middleware(server.Handler())))
	mux.Handle("/oauth/", oauthserver.New(nil, in, ws, store, cfg, logger))
	return mux
}

// startBot serves a bot of the SDK with settings.
func (w *sdkWorld) startBot(t *testing.T) {
	t.Helper()
	var bot *integration.Bot
	w.bot = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		bot.ServeHTTP(rw, r)
	}))
	t.Cleanup(w.bot.Close)
	site := "https://bot.example.com"
	bot = integration.New(integration.Manifest{
		Name:        "Bot",
		Description: map[string]string{"en_US": "A bot."},
		BaseURL:     w.bot.URL,
		HomepageURL: site,
		TermsURL:    site + "/terms",
		PrivacyURL:  site + "/privacy",
		Publisher: integration.Publisher{
			Name:  "Example",
			URL:   site,
			Email: "bot@example.com",
		},
		Support: integration.Support{URL: site},
		Scopes:  []integration.Scope{integration.ChatsRead},
	}, integration.NewMemoryStore(), integration.WithLogger(slog.New(slog.NewTextHandler(&w.logs, nil))),
		integration.WithOnInstall(func(context.Context, integration.Installation) error { return w.installFailure }),
		integration.WithSettings(func(rw http.ResponseWriter, _ *http.Request, s integration.Settings) {
			w.opened = append(w.opened, s)
			rw.WriteHeader(http.StatusNoContent)
		}))
}

// post calls a route as a user of the workspace, answering its status and
// decoding what it answers.
func (w *sdkWorld) post(t *testing.T, user types.IDV7, path string, body, out any) int {
	t.Helper()
	encoded, err := json.Marshal(body)
	require.NoError(t, err)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, w.api.URL+path, bytes.NewReader(encoded))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer ."+user.String()+".")
	req.Header.Set(workspace.Header, w.workspace.String())
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	answer, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	if resp.StatusCode >= http.StatusBadRequest {
		t.Logf("%s answered %d: %s", path, resp.StatusCode, answer)
		return resp.StatusCode
	}
	require.NoError(t, json.Unmarshal(answer, out))
	return resp.StatusCode
}

// open opens a page of the bot as a browser: its status and body.
func (w *sdkWorld) open(t *testing.T, page string) (int, string) {
	t.Helper()
	require.True(t, strings.HasPrefix(page, w.bot.URL+"/"), page)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, page, nil)
	require.NoError(t, err)
	// The way back leads to the web app, which this test does not serve.
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(body)
}

// stored is the integration as the database keeps it, with its tokens.
func (w *sdkWorld) stored(t *testing.T, id types.IDV7) string {
	t.Helper()
	var out string
	require.NoError(t, w.tx.QueryRow(t.Context(), `SELECT jsonb_build_object('integration', to_jsonb(i), 'tokens',
		(SELECT jsonb_agg(to_jsonb(t) ORDER BY t.token) FROM integrations_tokens t WHERE t.integration = i.id))::TEXT
		FROM integrations i WHERE i.id = $1`, id).Scan(&out))
	return out
}

// The SDK's bot against the server's own routes: an admin adds it, runs its
// setup, then opens its settings.
func Test_Settings_SDK_SQL(t *testing.T) {
	w := newSDKWorld(t)
	var preview integrations.PreviewOutput
	manifest := w.bot.URL + integration.ManifestPath
	require.Equal(t, http.StatusOK,
		w.post(t, w.admin, "/integrations/preview", map[string]string{"manifest_url": manifest}, &preview))
	assert.Equal(t, w.bot.URL+integration.SettingsPath, preview.SettingsURL)
	var added integrations.AddOutput
	require.Equal(t, http.StatusCreated, w.post(t, w.admin, "/integrations",
		map[string]string{"manifest_url": manifest, "manifest_digest": preview.ManifestDigest}, &added))
	id := added.Integration.ID
	settingsRoute := "/integrations/" + id.String() + "/settings"

	var redirect integrations.SettingsRedirectOutput
	assert.Equal(t, http.StatusConflict, w.post(t, w.admin, settingsRoute, nil, &redirect), "not set up")
	status, body := w.open(t, added.SetupRedirect)
	require.Equal(t, http.StatusFound, status, body)
	assert.Equal(t, http.StatusForbidden, w.post(t, w.member, settingsRoute, nil, &redirect), "not an admin")

	// The first opening gets the bot its access token, the second changes
	// nothing.
	var before string
	for range 2 {
		before = w.stored(t, id)
		require.Equal(t, http.StatusOK, w.post(t, w.admin, settingsRoute, nil, &redirect))
		status, body = w.open(t, redirect.SettingsRedirect)
		require.Equal(t, http.StatusNoContent, status, body)
	}
	assert.Equal(t, before, w.stored(t, id), "the secrets, the tokens and the state stay")
	require.Len(t, w.opened, 2)
	got := w.opened[1]
	assert.Equal(t, integration.SettingsAdmin{
		UserID: w.admin.String(), Name: "Alice Martin", EffectiveLocale: "fr_FR", EffectiveTimeZone: "Europe/Paris",
	}, got.Admin)
	assert.Equal(t, id.String(), got.Installation.ID)
	assert.Equal(t, w.api.URL, got.Installation.APIURL)
	assert.True(t, strings.HasSuffix(got.ReturnURL, "/workspace/integrations/"+id.String()), got.ReturnURL)

	status, body = w.open(t, redirect.SettingsRedirect)
	assert.Equal(t, http.StatusBadRequest, status, "used")
	assert.Contains(t, body, "Open the settings again from BusyPeople")

	// Who stopped being an admin in the meantime does not get in.
	require.Equal(t, http.StatusOK, w.post(t, w.admin, settingsRoute, nil, &redirect))
	w.exec(t, `UPDATE users_workspaces SET is_admin = FALSE WHERE "user" = $1`, w.admin)
	status, _ = w.open(t, redirect.SettingsRedirect)
	assert.Equal(t, http.StatusBadRequest, status)
	assert.Len(t, w.opened, 2)

	u, err := url.Parse(redirect.SettingsRedirect)
	require.NoError(t, err)
	require.NotEmpty(t, u.Query().Get("code"))
	assert.NotContains(t, w.logs.String(), u.Query().Get("code"), "the code is logged")
}
