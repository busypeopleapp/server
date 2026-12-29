package saas_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/saas"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/testhelpers"
	saasMock "busypeople.tech/server/testhelpers/mocks/internals/saas"
)

// testAudience is the address of the test instance.
const testAudience = "https://example.test"

type mocks struct {
	auth         *saasMock.Auth
	integrations *saasMock.Integrations
	plans        *saasMock.Plans
	settings     *saasMock.Settings
	users        *saasMock.Users
	workspaces   *saasMock.Workspaces
	wsSettings   *saasMock.WorkspaceSettings
	read         pgxmock.PgxConnIface
	write        pgxmock.PgxConnIface
}

func getInstance(t *testing.T) (*saas.Instance, *mocks) {
	t.Helper()
	handler, read, write := testhelpers.GetTestDB(t)
	m := &mocks{
		auth:         saasMock.NewAuth(t),
		integrations: saasMock.NewIntegrations(t),
		plans:        saasMock.NewPlans(t),
		settings:     saasMock.NewSettings(t),
		users:        saasMock.NewUsers(t),
		workspaces:   saasMock.NewWorkspaces(t),
		wsSettings:   saasMock.NewWorkspaceSettings(t),
		read:         read,
		write:        write,
	}
	return saas.New(
		m.auth, m.integrations, m.plans, m.settings, m.users, m.workspaces, m.wsSettings, handler, zap.NewNop(),
	), m
}

// newKey makes an Ed25519 key pair, its public key as the setting holds it.
func newKey(t *testing.T) (string, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(pub), priv
}

// expectEnabled expects the switch of the /saas routes to be read.
func expectEnabled(m *mocks, on bool) {
	m.settings.On("GetBool", mock.Anything, saas.SettingsCategory, saas.SettingsEnabled).
		Return(on, nil).Once()
}

// expectKeys expects the public keys setting to be read.
func expectKeys(m *mocks, value string) {
	m.settings.On("GetString", mock.Anything, saas.SettingsCategory, saas.SettingsPublicKeys).
		Return(value, nil).Once()
}

// expectAudience expects the instance's address to be read.
func expectAudience(m *mocks) {
	m.settings.On("GetBool", mock.Anything, settings.CommonCategory, settings.CommonInsecureMode).
		Return(false, nil).Once()
	m.settings.On("GetString", mock.Anything, settings.CommonCategory, settings.CommonAppDomain).
		Return("example.test", nil).Once()
}

// sign makes a SaaS token, with claims overriding the valid defaults.
func sign(t *testing.T, key ed25519.PrivateKey, edit func(*jwt.RegisteredClaims)) string {
	t.Helper()
	claims := jwt.RegisteredClaims{
		Audience:  jwt.ClaimStrings{testAudience},
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(30 * time.Second)),
		ID:        "token-1",
	}
	if edit != nil {
		edit(&claims)
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims).SignedString(key)
	require.NoError(t, err)
	return token
}
