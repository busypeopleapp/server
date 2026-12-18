package connections_test

import (
	"errors"
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/connections"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_Create(t *testing.T) {
	params := func() connections.Params {
		return connections.Params{
			Kind: connections.KindOIDC, Name: new(" Acme SSO "), Enabled: new(true),
			OIDC: &connections.OIDCConfig{Issuer: "https://sso.example.com/", ClientID: "cid", ClientSecret: "secret"},
		}
	}

	t.Run("adds a connection, its configuration encrypted, once its issuer is discovered", func(t *testing.T) {
		i, m := getInstance(t)
		m.allow(true, true)
		m.discoverer.EXPECT().Discover(mock.Anything, "https://sso.example.com/").Return(nil).Once()
		m.write.ExpectQuery("-- name: CountSSOConnections").WithArgs(m.ws).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(0)))
		c := connection(m, true)
		m.write.ExpectQuery("-- name: InsertSSOConnection").
			WithArgs(m.ws, connections.KindOIDC, "Acme SSO", pgxmock.AnyArg(), true).
			WillReturnRows(pgxmock.NewRows(columns).AddRow(row(t, c)...))
		m.expectLog(repository.AdminLogActionCreate)

		got, err := i.Create(t.Context(), m.ws, params(), m.admin)
		require.NoError(t, err)
		assert.Equal(t, c.ID, got.ID)
		assert.Equal(t, "Acme SSO", got.Name)
		assert.Equal(t, "https://sso.example.com/", got.OIDC.Issuer)
	})

	t.Run("a workspace whose plan does not include them cannot turn one on", func(t *testing.T) {
		i, m := getInstance(t)
		m.allow(false, true)
		_, err := i.Create(t.Context(), m.ws, params(), m.admin)
		require.ErrorIs(t, err, connections.ErrNotInPlan)
	})

	t.Run("nor when the instance turned them off", func(t *testing.T) {
		i, m := getInstance(t)
		m.allow(true, false)
		_, err := i.Create(t.Context(), m.ws, params(), m.admin)
		require.ErrorIs(t, err, connections.ErrOffOnInstance)
	})

	t.Run("an issuer that cannot be discovered is refused", func(t *testing.T) {
		i, m := getInstance(t)
		m.allow(true, true)
		m.discoverer.EXPECT().Discover(mock.Anything, mock.Anything).Return(errors.New("boom")).Once()
		_, err := i.Create(t.Context(), m.ws, params(), m.admin)
		require.ErrorIs(t, err, connections.ErrDiscovery)
		configErr, ok := errors.AsType[*connections.ConfigError](err)
		require.True(t, ok)
		assert.Equal(t, "oidc.issuer", configErr.Field)
	})

	t.Run("at most MaxConnections", func(t *testing.T) {
		i, m := getInstance(t)
		p := params()
		p.Enabled = nil
		m.write.ExpectQuery("-- name: CountSSOConnections").WithArgs(m.ws).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(connections.MaxConnections)))
		m.discoverer.EXPECT().Discover(mock.Anything, mock.Anything).Return(nil).Once()
		_, err := i.Create(t.Context(), m.ws, p, m.admin)
		require.ErrorIs(t, err, connections.ErrTooManyConnections)
	})

	for field, change := range map[string]func(p *connections.Params){
		"kind":               func(p *connections.Params) { p.Kind = "kerberos" },
		"saml":               func(p *connections.Params) { p.SAML = &connections.SAMLConfig{} },
		"ldap":               func(p *connections.Params) { p.LDAP = &connections.LDAPConfig{} },
		"name":               func(p *connections.Params) { p.Name = new(" ") },
		"oidc.issuer":        func(p *connections.Params) { p.OIDC.Issuer = "http://sso.example.com" },
		"oidc.client_id":     func(p *connections.Params) { p.OIDC.ClientID = "" },
		"oidc.client_secret": func(p *connections.Params) { p.OIDC.ClientSecret = "" },
		"oidc.email_claim":   func(p *connections.Params) { p.OIDC.EmailClaim = "bad claim" },
	} {
		t.Run("refuses an invalid "+field, func(t *testing.T) {
			i, m := getInstance(t)
			p := params()
			change(&p)
			_, err := i.Create(t.Context(), m.ws, p, m.admin)
			configErr, ok := errors.AsType[*connections.ConfigError](err)
			require.True(t, ok, err)
			assert.Equal(t, field, configErr.Field)
		})
	}

	t.Run("plain HTTP is fine on a loopback issuer", func(t *testing.T) {
		i, m := getInstance(t)
		p := params()
		p.Enabled, p.OIDC.Issuer = nil, "http://127.0.0.1:8080"
		m.discoverer.EXPECT().Discover(mock.Anything, "http://127.0.0.1:8080").Return(nil).Once()
		m.write.ExpectQuery("-- name: CountSSOConnections").WithArgs(m.ws).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(0)))
		m.write.ExpectQuery("-- name: InsertSSOConnection").
			WithArgs(m.ws, connections.KindOIDC, "Acme SSO", pgxmock.AnyArg(), false).
			WillReturnRows(pgxmock.NewRows(columns).AddRow(row(t, connection(m, false))...))
		m.expectLog(repository.AdminLogActionCreate)
		_, err := i.Create(t.Context(), m.ws, p, m.admin)
		require.NoError(t, err)
	})
}

func TestInstance_Update(t *testing.T) {
	t.Run("an empty secret keeps the current one, and a known issuer is not discovered again", func(t *testing.T) {
		i, m := getInstance(t)
		c := connection(m, false)
		expectGet(t, m.read, c)
		m.write.ExpectQuery("-- name: UpdateSSOConnection").
			WithArgs("Renamed", pgxmock.AnyArg(), false, c.ID, m.ws).
			WillReturnRows(pgxmock.NewRows(columns).AddRow(row(t, c)...))
		m.expectLog(repository.AdminLogActionUpdate)

		got, err := i.Update(t.Context(), m.ws, c.ID, connections.Params{
			Name: new("Renamed"),
			OIDC: &connections.OIDCConfig{Issuer: c.OIDC.Issuer, ClientID: "cid2"},
		}, m.admin)
		require.NoError(t, err)
		assert.Equal(t, "secret", got.OIDC.ClientSecret)
		assert.Equal(t, "cid2", got.OIDC.ClientID)
	})

	t.Run("turning one on discovers its issuer", func(t *testing.T) {
		i, m := getInstance(t)
		c := connection(m, false)
		m.allow(true, true)
		expectGet(t, m.read, c)
		m.discoverer.EXPECT().Discover(mock.Anything, c.OIDC.Issuer).Return(nil).Once()
		m.write.ExpectQuery("-- name: UpdateSSOConnection").
			WithArgs("Acme SSO", pgxmock.AnyArg(), true, c.ID, m.ws).
			WillReturnRows(pgxmock.NewRows(columns).AddRow(row(t, c)...))
		m.expectLog(repository.AdminLogActionUpdate)

		got, err := i.Update(t.Context(), m.ws, c.ID, connections.Params{Enabled: new(true)}, m.admin)
		require.NoError(t, err)
		assert.True(t, got.Enabled)
	})

	t.Run("another workspace's connection is not found", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		m.read.ExpectQuery("-- name: SelectSSOConnection :one").WithArgs(id, m.ws).
			WillReturnRows(pgxmock.NewRows(columns))
		_, err := i.Update(t.Context(), m.ws, id, connections.Params{}, m.admin)
		require.ErrorIs(t, err, connections.ErrNoSuchConnection)
	})
}

func TestInstance_Delete(t *testing.T) {
	i, m := getInstance(t)
	c := connection(m, true)
	expectGet(t, m.read, c)
	m.write.ExpectExec("-- name: DeleteSSOConnection").WithArgs(c.ID, m.ws).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))
	m.expectLog(repository.AdminLogActionDelete)

	require.NoError(t, i.Delete(t.Context(), m.ws, c.ID, m.admin))
}

func TestInstance_List(t *testing.T) {
	i, m := getInstance(t)
	a, b := connection(m, true), connection(m, false)
	m.read.ExpectQuery("-- name: SelectSSOConnections").WithArgs(m.ws).
		WillReturnRows(pgxmock.NewRows(columns).AddRow(row(t, a)...).AddRow(row(t, b)...))

	list, err := i.List(t.Context(), m.ws)
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Equal(t, "secret", list[0].OIDC.ClientSecret)
	assert.False(t, list[1].Enabled)
}
