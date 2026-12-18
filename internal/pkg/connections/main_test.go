package connections_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/connections"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/sealed"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	connMocks "busypeople.tech/server/testhelpers/mocks/internals/connections"
)

var (
	testKey = settings.SensitiveKey([]byte("12345678901234567890123456789012"))
	columns = []string{"id", "workspace", "kind", "name", "config", "enabled", "created", "updated"}
)

type mocks struct {
	adminLogs  *connMocks.AdminLogs
	settings   *connMocks.Settings
	wsSettings *connMocks.WorkspaceSettings
	plans      *connMocks.Plans
	discoverer *connMocks.Discoverer
	directory  *connMocks.Directory
	read       pgxmock.PgxConnIface
	write      pgxmock.PgxConnIface
	ws         types.IDV7
	admin      types.IDV7
}

func getInstance(t *testing.T) (*connections.Instance, *mocks) {
	t.Helper()
	dbDriver, read, write := testhelpers.GetTestDB(t)
	m := &mocks{
		adminLogs:  connMocks.NewAdminLogs(t),
		settings:   connMocks.NewSettings(t),
		wsSettings: connMocks.NewWorkspaceSettings(t),
		plans:      connMocks.NewPlans(t),
		discoverer: connMocks.NewDiscoverer(t),
		directory:  connMocks.NewDirectory(t),
		read:       read,
		write:      write,
		ws:         types.NewIDV7Random(),
		admin:      types.NewIDV7Random(),
	}
	i := connections.New(m.adminLogs, m.settings, m.wsSettings, m.plans, dbDriver, testKey, m.discoverer, m.directory,
		zap.NewNop())
	return i, m
}

// allow makes the plan include the connections, or not, and the instance
// allow OpenID Connect, SAML and LDAP, or not.
func (m *mocks) allow(inPlan, onInstance bool) {
	ent := plans.NewEntitlements(nil)
	if !inPlan {
		ent = plans.NewEntitlements(plans.NewPlan(&repository.Plan{}, nil, nil))
	}
	m.plans.EXPECT().Entitlements(mock.Anything, m.ws).Return(ent, nil).Maybe()
	m.settings.EXPECT().GetBool(mock.Anything, mock.Anything, connections.SettingOIDC).Return(onInstance, nil).Maybe()
	m.settings.EXPECT().GetBool(mock.Anything, mock.Anything, connections.SettingSAML).Return(onInstance, nil).Maybe()
	m.settings.EXPECT().GetBool(mock.Anything, mock.Anything, connections.SettingLDAP).Return(onInstance, nil).Maybe()
}

// expectLog expects an admin log entry of action.
func (m *mocks) expectLog(action repository.AdminLogAction) {
	m.adminLogs.EXPECT().Create(mock.Anything, mock.MatchedBy(func(p adminlogs.CreateParams) bool {
		return p.Action == action && p.SubjectType == repository.AdminLogSubjectTypeWorkspaceSsoConnection &&
			p.Metadata["client_secret"] == "" && *p.Admin == m.admin
	})).Return(&adminlogs.AdminLog{}, nil).Once()
}

// row is the row of a connection, its configuration encrypted.
func row(t *testing.T, c connections.Connection) []any {
	t.Helper()
	var config any = c.OIDC
	switch {
	case c.SAML != nil:
		config = c.SAML
	case c.LDAP != nil:
		config = c.LDAP
	}
	plain, err := json.Marshal(config)
	require.NoError(t, err)
	sealedConfig, err := sealed.Seal(testKey, plain)
	require.NoError(t, err)
	return []any{c.ID, c.Workspace, c.Kind, c.Name, sealedConfig, c.Enabled, time.Now(), time.Now()}
}

// connection is an OpenID Connect connection of the test workspace.
func connection(m *mocks, enabled bool) connections.Connection {
	return connections.Connection{
		ID: types.NewIDV7Random(), Workspace: m.ws, Kind: connections.KindOIDC, Name: "Acme SSO", Enabled: enabled,
		OIDC: &connections.OIDCConfig{Issuer: "https://sso.example.com", ClientID: "cid", ClientSecret: "secret"},
	}
}

// expectGet makes c the connection of the test workspace on conn.
func expectGet(t *testing.T, conn pgxmock.PgxConnIface, c connections.Connection) {
	t.Helper()
	conn.ExpectQuery("-- name: SelectSSOConnection :one").WithArgs(c.ID, c.Workspace).
		WillReturnRows(pgxmock.NewRows(columns).AddRow(row(t, c)...))
}
