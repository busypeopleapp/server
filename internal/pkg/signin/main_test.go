package signin_test

import (
	"net/url"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/signin"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	signinMocks "busypeople.tech/server/testhelpers/mocks/internals/signin"
)

const (
	apiURL      = "https://api.example.com"
	webCallback = "https://acme.example.com/auth/callback"
)

var identityColumns = []string{
	"id", "user", "provider", "subject", "connection", "email", "created", "last_used", "refresh_token",
}

var testKey = settings.SensitiveKey([]byte("12345678901234567890123456789012"))

type mocks struct {
	settings   *signinMocks.Settings
	wsSettings *signinMocks.WorkspaceSettings
	workspaces *signinMocks.Workspaces
	users      *signinMocks.Users
	auth       *signinMocks.Auth
	mailing    *signinMocks.Mailing
	conns      *signinMocks.Connections
	domains    *signinMocks.Domains
	store      *testhelpers.MemoryStore
	read       pgxmock.PgxConnIface
	write      pgxmock.PgxConnIface
	idp        *testhelpers.FakeIDP
	ws         types.IDV7
}

func getInstance(t *testing.T) (*signin.Instance, *mocks) {
	t.Helper()
	dbDriver, read, write := testhelpers.GetTestDB(t)
	idp := testhelpers.NewFakeIDP(t)
	m := &mocks{
		settings:   signinMocks.NewSettings(t),
		wsSettings: signinMocks.NewWorkspaceSettings(t),
		workspaces: signinMocks.NewWorkspaces(t),
		users:      signinMocks.NewUsers(t),
		auth:       signinMocks.NewAuth(t),
		mailing:    signinMocks.NewMailing(t),
		conns:      signinMocks.NewConnections(t),
		domains:    signinMocks.NewDomains(t),
		store:      testhelpers.NewMemoryStore(),
		read:       read,
		write:      write,
		idp:        idp,
		ws:         testhelpers.GetTestWorkspace(t).ID(),
	}
	oidcAt := func(issuer string) signin.OIDCEndpoint {
		return signin.OIDCEndpoint{
			Issuer:   issuer,
			AuthURL:  idp.Server.URL + "/authorize",
			TokenURL: idp.Server.URL + "/token",
			JWKSURL:  idp.Server.URL + "/jwks",
		}
	}
	endpoints := signin.Endpoints{
		Google:    oidcAt(idp.Server.URL),
		Apple:     oidcAt(idp.Server.URL),
		Microsoft: oidcAt(idp.Server.URL + "/{tenantid}/v2.0"),
		LinkedIn:  oidcAt(idp.Server.URL),
		GitHub: signin.GitHubEndpoint{
			AuthURL:  idp.Server.URL + "/authorize",
			TokenURL: idp.Server.URL + "/token",
			APIURL:   idp.Server.URL,
		},
	}
	i := signin.New(m.settings, m.wsSettings, m.workspaces, m.users, m.auth, m.mailing, m.conns, m.domains, dbDriver,
		m.store, testKey, endpoints, apiURL+"/", zap.NewNop())

	m.mailing.On("Enabled", mock.Anything).Return(false).Maybe()
	ws := testhelpers.GetTestWorkspace(t)
	m.workspaces.On("Get", mock.Anything, m.ws).Return(ws, nil).Maybe()
	m.workspaces.On("BuildLink", mock.Anything, types.NewNullIDV7FromIDV7(&m.ws), "/auth/callback").
		Return(webCallback, nil).Maybe()
	return i, m
}

// offer makes the instance and the workspace offer a provider, with
// credentials.
func offer(m *mocks, provider string) {
	m.settings.On("GetBool", mock.Anything, signin.SettingsCategory, signin.SettingMethod(provider)).
		Return(true, nil).Maybe()
	m.settings.On("GetString", mock.Anything, signin.SettingsCategory, mock.Anything).
		Return("value", nil).Maybe()
	m.wsSettings.On("Bool", mock.Anything, mock.Anything, signin.WorkspaceMethod(provider)).Return(true, nil).Maybe()
	m.wsSettings.On("EmailAllowed", mock.Anything, mock.Anything, mock.Anything).Return(true, nil).Maybe()
}

// started is a sign-in under way and what its provider was asked.
type started struct {
	signin.Started

	query url.Values
}

// start starts a sign-in with provider in the test workspace.
func start(t *testing.T, i *signin.Instance, m *mocks, p signin.StartParams) started {
	t.Helper()
	if p.Workspace == "" && p.Ticket == "" {
		p.Workspace = m.ws.String()
	}
	s, err := i.Start(t.Context(), p)
	require.NoError(t, err)
	u, err := url.Parse(s.URL)
	require.NoError(t, err)
	return started{Started: s, query: u.Query()}
}

// callback answers a sign-in as the provider, with claims (the nonce
// added), and returns the web app's callback parameters.
func callback(
	t *testing.T,
	i *signin.Instance,
	m *mocks,
	provider string,
	s started,
	claims map[string]any,
) url.Values {
	t.Helper()
	if claims != nil {
		claims["nonce"] = s.query.Get("nonce")
		m.idp.SetClaims(claims)
	}
	redirect, err := i.Callback(t.Context(), provider, signin.CallbackParams{
		State: s.query.Get("state"), Code: "provider-code", Cookie: s.Cookie,
	})
	require.NoError(t, err)
	u, err := url.Parse(redirect)
	require.NoError(t, err)
	require.Equal(t, webCallback, u.Scheme+"://"+u.Host+u.Path)
	return u.Query()
}

// expectNoIdentity makes the identity of provider and subject unknown.
func expectNoIdentity(m *mocks, provider, subject string) {
	m.read.ExpectQuery("-- name: SelectAuthIdentityBySubject").WithArgs(provider, subject).
		WillReturnRows(pgxmock.NewRows(identityColumns))
}

// expectIdentity makes the identity of provider and subject linked to user.
func expectIdentity(conn pgxmock.PgxConnIface, provider, subject string, user types.IDV7) types.IDV7 {
	id := types.NewIDV7Random()
	conn.ExpectQuery("-- name: SelectAuthIdentityBySubject").WithArgs(provider, subject).
		WillReturnRows(pgxmock.NewRows(identityColumns).AddRow(id, user, provider, subject, types.NullIDV7{},
			"old@bar.com", time.Now(), db.FromTimePTR(nil), db.NullString("")))
	return id
}

// account is the test user, found by its id (and its email when trusted).
func account(t *testing.T, m *mocks, byEmail bool) users.User {
	t.Helper()
	usr := testhelpers.GetTestUser(t)
	if byEmail {
		m.users.On("GetByEmail", mock.Anything, "foo@bar.com").Return(usr, nil).Once()
	}
	m.users.On("Get", mock.Anything, usr.ID(), mock.Anything).Return(usr, nil).Maybe()
	m.users.On("Get", mock.Anything, usr.ID()).Return(usr, nil).Maybe()
	return usr
}

// expectMail turns the mails on, and expects one of template to user,
// which it returns once sent.
func expectMail(m *mocks, user types.IDV7, template string) func() *mailing.Message {
	m.mailing.ExpectedCalls = nil
	m.mailing.On("Enabled", mock.Anything).Return(true).Once()
	var sent *mailing.Message
	m.mailing.On("NewMail", mock.Anything, mock.MatchedBy(func(msg *mailing.Message) bool {
		return msg.Template == template && msg.Recipient == user
	})).Run(func(args mock.Arguments) {
		sent, _ = args.Get(1).(*mailing.Message)
	}).Return(types.NewIDV7Random(), nil).Once()
	return func() *mailing.Message { return sent }
}
