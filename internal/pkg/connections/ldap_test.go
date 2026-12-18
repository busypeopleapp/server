package connections_test

import (
	"context"
	"crypto/tls"
	"errors"
	"testing"

	"github.com/go-ldap/ldap/v3"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/connections"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	connMocks "busypeople.tech/server/testhelpers/mocks/internals/connections"
)

func ldapConfig() connections.LDAPConfig {
	return connections.LDAPConfig{
		URL:          "ldaps://dc1.example.com",
		BindDN:       "CN=busypeople,OU=Services,DC=example,DC=com",
		BindPassword: "service-secret",
		BaseDN:       "OU=Staff,DC=example,DC=com",
	}
}

func TestInstance_CreateLDAP(t *testing.T) {
	params := func() connections.Params {
		cfg := ldapConfig()
		return connections.Params{Kind: connections.KindLDAP, Name: new("Acme AD"), Enabled: new(true), LDAP: &cfg}
	}

	t.Run("adds a connection once its directory answers", func(t *testing.T) {
		i, m := getInstance(t)
		m.allow(true, true)
		m.directory.EXPECT().Check(mock.Anything, ldapConfig()).Return(nil).Once()
		m.write.ExpectQuery("-- name: CountSSOConnections").WithArgs(m.ws).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(0)))
		c := ldapConnection(m, true)
		m.write.ExpectQuery("-- name: InsertSSOConnection").
			WithArgs(m.ws, connections.KindLDAP, "Acme AD", pgxmock.AnyArg(), true).
			WillReturnRows(pgxmock.NewRows(columns).AddRow(row(t, c)...))
		m.adminLogs.EXPECT().Create(mock.Anything, mock.MatchedBy(func(p adminlogs.CreateParams) bool {
			return p.Action == repository.AdminLogActionCreate && p.Metadata["url"] == "ldaps://dc1.example.com" &&
				p.Metadata["bind_password"] == ""
		})).Return(nil, nil).Once()

		got, err := i.Create(t.Context(), m.ws, params(), m.admin)
		require.NoError(t, err)
		require.NotNil(t, got.LDAP)
		assert.Equal(t, "service-secret", got.LDAP.BindPassword)
	})

	for name, tc := range map[string]struct {
		err   error
		field string
	}{
		"unreachable":     {err: connections.ErrDirectoryUnreachable, field: "ldap.url"},
		"service account": {err: connections.ErrDirectoryBind, field: "ldap.bind_dn"},
		"base DN":         {err: connections.ErrDirectoryBaseDN, field: "ldap.base_dn"},
	} {
		t.Run("a directory that refuses is refused: "+name, func(t *testing.T) {
			i, m := getInstance(t)
			m.allow(true, true)
			m.directory.EXPECT().Check(mock.Anything, mock.Anything).Return(tc.err).Once()
			_, err := i.Create(t.Context(), m.ws, params(), m.admin)
			require.ErrorIs(t, err, tc.err)
			configErr, ok := errors.AsType[*connections.ConfigError](err)
			require.True(t, ok)
			assert.Equal(t, tc.field, configErr.Field)
		})
	}

	for field, change := range map[string]func(cfg *connections.LDAPConfig){
		"ldap.url":             func(cfg *connections.LDAPConfig) { cfg.URL = "https://dc1.example.com" },
		"ldap.start_tls":       func(cfg *connections.LDAPConfig) { cfg.URL = "ldap://dc1.example.com" },
		"ldap.ca_cert":         func(cfg *connections.LDAPConfig) { cfg.CACert = "nope" },
		"ldap.bind_dn":         func(cfg *connections.LDAPConfig) { cfg.BindDN = "not a dn" },
		"ldap.bind_password":   func(cfg *connections.LDAPConfig) { cfg.BindPassword = "" },
		"ldap.base_dn":         func(cfg *connections.LDAPConfig) { cfg.BaseDN = "" },
		"ldap.user_filter":     func(cfg *connections.LDAPConfig) { cfg.UserFilter = "(mail=x)" },
		"ldap.email_attribute": func(cfg *connections.LDAPConfig) { cfg.EmailAttribute = "bad attr" },
	} {
		t.Run("refuses an invalid "+field, func(t *testing.T) {
			i, m := getInstance(t)
			p := params()
			change(p.LDAP)
			_, err := i.Create(t.Context(), m.ws, p, m.admin)
			configErr, ok := errors.AsType[*connections.ConfigError](err)
			require.True(t, ok, err)
			assert.Equal(t, field, configErr.Field)
		})
	}

	t.Run("ldap:// with StartTLS is fine", func(t *testing.T) {
		i, m := getInstance(t)
		p := params()
		p.Enabled = nil
		p.LDAP.URL, p.LDAP.StartTLS = "ldap://dc1.example.com:389", true
		p.LDAP.UserFilter = "(&(objectClass=user)(userPrincipalName={email}))"
		m.directory.EXPECT().Check(mock.Anything, mock.Anything).Return(nil).Once()
		m.write.ExpectQuery("-- name: CountSSOConnections").WithArgs(m.ws).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(0)))
		m.write.ExpectQuery("-- name: InsertSSOConnection").
			WithArgs(m.ws, connections.KindLDAP, "Acme AD", pgxmock.AnyArg(), false).
			WillReturnRows(pgxmock.NewRows(columns).AddRow(row(t, ldapConnection(m, false))...))
		m.adminLogs.EXPECT().Create(mock.Anything, mock.Anything).Return(nil, nil).Once()
		_, err := i.Create(t.Context(), m.ws, p, m.admin)
		require.NoError(t, err)
	})
}

func TestInstance_UpdateLDAP(t *testing.T) {
	i, m := getInstance(t)
	c := ldapConnection(m, false)
	expectGet(t, m.read, c)
	m.write.ExpectQuery("-- name: UpdateSSOConnection").
		WithArgs("Acme AD", pgxmock.AnyArg(), false, c.ID, m.ws).
		WillReturnRows(pgxmock.NewRows(columns).AddRow(row(t, c)...))
	m.expectLog(repository.AdminLogActionUpdate)

	cfg := ldapConfig()
	cfg.BindPassword, cfg.EmailAttribute = "", "userPrincipalName"
	got, err := i.Update(t.Context(), m.ws, c.ID, connections.Params{LDAP: &cfg}, m.admin)
	require.NoError(t, err)
	assert.Equal(t, "service-secret", got.LDAP.BindPassword)
	assert.Equal(t, "userPrincipalName", got.LDAP.EmailAttribute)
}

func TestInstance_TestLDAP(t *testing.T) {
	t.Run("checks the directory, and finds a user", func(t *testing.T) {
		i, m := getInstance(t)
		c := ldapConnection(m, false)
		expectGet(t, m.read, c)
		expectGet(t, m.read, c)
		m.directory.EXPECT().Check(mock.Anything, *c.LDAP).Return(nil).Once()
		m.directory.EXPECT().Find(mock.Anything, *c.LDAP, "foo@bar.com").
			Return(connections.LDAPEntry{DN: "CN=Foo", ID: "entryUUID:1", Email: "foo@bar.com"}, nil).Once()

		_, err := i.TestLDAP(t.Context(), m.ws, c.ID, "")
		require.NoError(t, err)
		entry, err := i.TestLDAP(t.Context(), m.ws, c.ID, "foo@bar.com")
		require.NoError(t, err)
		assert.Equal(t, "entryUUID:1", entry.ID)
	})

	t.Run("another kind of connection is not tested", func(t *testing.T) {
		i, m := getInstance(t)
		c := connection(m, false)
		expectGet(t, m.read, c)
		_, err := i.TestLDAP(t.Context(), m.ws, c.ID, "")
		require.ErrorIs(t, err, connections.ErrNotLDAP)
	})
}

func TestLDAPDirectory(t *testing.T) {
	directory := func(t *testing.T) (connections.LDAPDirectory, *connMocks.LDAPConn, *string) {
		t.Helper()
		conn := connMocks.NewLDAPConn(t)
		var dialed string
		return connections.NewLDAPDirectory(
			func(_ context.Context, url string, cfg *tls.Config) (connections.LDAPConn, error) {
				dialed = url + " " + cfg.ServerName
				return conn, nil
			},
		), conn, &dialed
	}
	cfg := ldapConfig()
	found := func(attrs ...*ldap.EntryAttribute) *ldap.SearchResult {
		return &ldap.SearchResult{Entries: []*ldap.Entry{{
			DN:         "CN=Foo,OU=Staff,DC=example,DC=com",
			Attributes: append([]*ldap.EntryAttribute{{Name: "mail", Values: []string{"Foo@Bar.com"}}}, attrs...),
		}}}
	}

	t.Run("checks the base DN with the service account", func(t *testing.T) {
		d, conn, dialed := directory(t)
		conn.EXPECT().Bind(cfg.BindDN, cfg.BindPassword).Return(nil).Once()
		conn.EXPECT().Search(mock.MatchedBy(func(r *ldap.SearchRequest) bool {
			return r.BaseDN == cfg.BaseDN && r.Scope == ldap.ScopeBaseObject
		})).Return(&ldap.SearchResult{}, nil).Once()
		conn.EXPECT().Close().Return(nil).Once()

		require.NoError(t, d.Check(t.Context(), cfg))
		assert.Equal(t, "ldaps://dc1.example.com dc1.example.com", *dialed)
	})

	t.Run("upgrades ldap:// with StartTLS", func(t *testing.T) {
		d, conn, _ := directory(t)
		c := cfg
		c.URL, c.StartTLS = "ldap://dc1.example.com", true
		conn.EXPECT().StartTLS(mock.Anything).Return(nil).Once()
		conn.EXPECT().Bind(mock.Anything, mock.Anything).Return(nil).Once()
		conn.EXPECT().Search(mock.Anything).Return(&ldap.SearchResult{}, nil).Once()
		conn.EXPECT().Close().Return(nil).Once()
		require.NoError(t, d.Check(t.Context(), c))
	})

	t.Run("a refused service account, or base DN", func(t *testing.T) {
		d, conn, _ := directory(t)
		conn.EXPECT().Bind(mock.Anything, mock.Anything).
			Return(ldap.NewError(ldap.LDAPResultInvalidCredentials, errors.New("no"))).Once()
		conn.EXPECT().Close().Return(nil)
		require.ErrorIs(t, d.Check(t.Context(), cfg), connections.ErrDirectoryBind)

		d, conn, _ = directory(t)
		conn.EXPECT().Bind(mock.Anything, mock.Anything).Return(nil).Once()
		conn.EXPECT().Search(mock.Anything).
			Return(nil, ldap.NewError(ldap.LDAPResultNoSuchObject, errors.New("no"))).Once()
		conn.EXPECT().Close().Return(nil)
		require.ErrorIs(t, d.Check(t.Context(), cfg), connections.ErrDirectoryBaseDN)
	})

	t.Run("authenticates the user of an email, the filter escaped", func(t *testing.T) {
		d, conn, _ := directory(t)
		conn.EXPECT().Bind(cfg.BindDN, cfg.BindPassword).Return(nil).Once()
		conn.EXPECT().Search(mock.MatchedBy(func(r *ldap.SearchRequest) bool {
			return r.Filter == `(mail=foo\2a@bar.com)` && r.SizeLimit == 2
		})).Return(found(&ldap.EntryAttribute{
			Name: "objectGUID", ByteValues: [][]byte{{0xde, 0xad}}, Values: []string{"\xde\xad"},
		}), nil).Once()
		conn.EXPECT().Bind("CN=Foo,OU=Staff,DC=example,DC=com", "user-secret").Return(nil).Once()
		conn.EXPECT().Close().Return(nil).Once()

		entry, err := d.Authenticate(t.Context(), cfg, "foo*@bar.com", "user-secret")
		require.NoError(t, err)
		assert.Equal(t, "objectGUID:dead", entry.ID)
		assert.Equal(t, "foo@bar.com", entry.Email)
	})

	t.Run("a wrong password", func(t *testing.T) {
		d, conn, _ := directory(t)
		conn.EXPECT().Bind(cfg.BindDN, cfg.BindPassword).Return(nil).Once()
		conn.EXPECT().Search(mock.Anything).Return(found(), nil).Once()
		conn.EXPECT().Bind("CN=Foo,OU=Staff,DC=example,DC=com", "wrong").
			Return(ldap.NewError(ldap.LDAPResultInvalidCredentials, errors.New("no"))).Once()
		conn.EXPECT().Close().Return(nil).Once()

		_, err := d.Authenticate(t.Context(), cfg, "foo@bar.com", "wrong")
		require.ErrorIs(t, err, connections.ErrDirectoryBadPassword)
	})

	t.Run("an empty password never reaches the directory", func(t *testing.T) {
		d, _, dialed := directory(t)
		_, err := d.Authenticate(t.Context(), cfg, "foo@bar.com", "")
		require.ErrorIs(t, err, connections.ErrDirectoryBadPassword)
		assert.Empty(t, *dialed)
	})

	t.Run("no user, or several", func(t *testing.T) {
		d, conn, _ := directory(t)
		conn.EXPECT().Bind(mock.Anything, mock.Anything).Return(nil)
		conn.EXPECT().Search(mock.Anything).Return(&ldap.SearchResult{}, nil).Once()
		conn.EXPECT().Search(mock.Anything).
			Return(nil, ldap.NewError(ldap.LDAPResultSizeLimitExceeded, errors.New("two"))).Once()
		conn.EXPECT().Close().Return(nil)

		_, err := d.Find(t.Context(), cfg, "foo@bar.com")
		require.ErrorIs(t, err, connections.ErrDirectoryNoUser)
		_, err = d.Find(t.Context(), cfg, "foo@bar.com")
		require.ErrorIs(t, err, connections.ErrDirectoryNoUser)
	})

	t.Run("a directory that cannot be dialed", func(t *testing.T) {
		d := connections.NewLDAPDirectory(func(context.Context, string, *tls.Config) (connections.LDAPConn, error) {
			return nil, errors.New("refused")
		})
		require.ErrorIs(t, d.Check(t.Context(), cfg), connections.ErrDirectoryUnreachable)
	})

	t.Run("the real dialer fails on a closed port", func(t *testing.T) {
		c := cfg
		c.URL = "ldaps://127.0.0.1:1"
		require.ErrorIs(t, connections.NewLDAPDirectory(nil).Check(t.Context(), c), connections.ErrDirectoryUnreachable)
	})
}

// ldapConnection is an LDAP connection of the test workspace.
func ldapConnection(m *mocks, enabled bool) connections.Connection {
	cfg := ldapConfig()
	return connections.Connection{
		ID: types.NewIDV7Random(), Workspace: m.ws, Kind: connections.KindLDAP, Name: "Acme AD", Enabled: enabled,
		LDAP: &cfg,
	}
}
