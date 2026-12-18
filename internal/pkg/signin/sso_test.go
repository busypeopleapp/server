package signin_test

import (
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/connections"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/sealed"
	"busypeople.tech/server/internal/pkg/signin"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_SSO(t *testing.T) {
	t.Run("starts at the connection's issuer, asking for a refresh token", func(t *testing.T) {
		i, m := getInstance(t)
		c := connection(m, true)
		method := connections.Method(c)

		s := start(t, i, m, signin.StartParams{Provider: method})
		assert.Equal(t, "client-id", s.query.Get("client_id"))
		assert.Equal(t, apiURL+"/auth/sso/"+c.ID.String()+"/callback", s.query.Get("redirect_uri"))
		assert.Contains(t, s.query.Get("scope"), "offline_access")
		assert.Equal(t, "offline", s.query.Get("access_type"))
		assert.NotEmpty(t, s.query.Get("nonce"))
		assert.Equal(t, "S256", s.query.Get("code_challenge_method"))
	})

	t.Run("a first sign-in on a verified domain links the identity, with its refresh token", func(t *testing.T) {
		i, m := getInstance(t)
		c := connection(m, true)
		method := connections.Method(c)
		usr := account(t, m, true)
		m.domains.EXPECT().Covers(mock.Anything, m.ws, "foo@bar.com").Return(true, nil)
		m.idp.SetRefreshToken("rt-1", false)

		s := start(t, i, m, signin.StartParams{Provider: method})
		expectNoIdentity(m, method, "sso-1")
		got := callback(
			t,
			i,
			m,
			method,
			s,
			map[string]any{"sub": "sso-1", "email": "Foo@Bar.com", "amr": []string{"pwd", "mfa"}},
		)
		require.NotEmpty(t, got.Get("code"), got.Encode())
		assert.Equal(t, method, got.Get("provider"))

		connID := types.NewNullIDV7FromIDV7(&c.ID)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertAuthIdentity").
			WithArgs(usr.ID(), method, "sso-1", "foo@bar.com", connID, pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows(identityColumns).AddRow(types.NewIDV7Random(), usr.ID(),
				method, "sso-1", connID, "foo@bar.com", time.Now(), db.FromTimePTR(nil), db.NullString("x")))
		m.write.ExpectCommit()

		signed, err := i.TradeSignIn(t.Context(), got.Get("code"), types.NewNullIDV7FromIDV7(&m.ws))
		require.NoError(t, err)
		assert.Equal(t, method, signed.Provider)
		assert.True(t, signed.MFA)
	})

	t.Run("an email outside the verified domains goes back with domain_not_verified", func(t *testing.T) {
		i, m := getInstance(t)
		c := connection(m, true)
		method := connections.Method(c)
		m.domains.EXPECT().Covers(mock.Anything, m.ws, "foo@bar.com").Return(false, nil)

		s := start(t, i, m, signin.StartParams{Provider: method})
		expectNoIdentity(m, method, "sso-1")
		got := callback(t, i, m, method, s, map[string]any{"sub": "sso-1", "email": "foo@bar.com"})
		assert.Equal(t, signin.ErrorDomainNotVerified, got.Get("error"))
	})

	t.Run("a linked identity of an account outside the verified domains is refused", func(t *testing.T) {
		i, m := getInstance(t)
		c := connection(m, true)
		method := connections.Method(c)
		usr := account(t, m, false)
		m.domains.EXPECT().Covers(mock.Anything, m.ws, usr.Email()).Return(false, nil)

		s := start(t, i, m, signin.StartParams{Provider: method})
		expectIdentity(m.read, method, "sso-1", usr.ID())
		got := callback(t, i, m, method, s, map[string]any{"sub": "sso-1"})
		assert.Equal(t, signin.ErrorDomainNotVerified, got.Get("error"))
	})

	t.Run("a connection that cannot sign in is not offered", func(t *testing.T) {
		i, m := getInstance(t)
		c := connection(m, false)

		on, err := i.Allowed(t.Context(), m.ws, connections.Method(c))
		require.NoError(t, err)
		assert.False(t, on)
	})

	t.Run("lists the connections of the login page", func(t *testing.T) {
		i, m := getInstance(t)
		c := connection(m, true)
		m.conns.EXPECT().Usable(mock.Anything, m.ws).Return([]connections.Connection{c}, nil)

		list, err := i.WorkspaceConnections(t.Context(), m.ws)
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, "Acme SSO", list[0].Name)
		assert.Equal(t, apiURL+"/auth/sso/"+c.ID.String()+"/start?workspace="+m.ws.String(), list[0].StartURL)
	})

	t.Run("ConnectionMethod names a connection's method", func(t *testing.T) {
		id := types.NewIDV7Random()
		method, ok := signin.ConnectionMethod(connections.KindOIDC, id.String())
		require.True(t, ok)
		assert.Equal(t, "oidc:"+id.String(), method)
		method, ok = signin.ConnectionMethod(connections.KindSAML, id.String())
		require.True(t, ok)
		assert.Equal(t, "saml:"+id.String(), method)
		_, ok = signin.ConnectionMethod(connections.KindOIDC, "nope")
		assert.False(t, ok)
		_, ok = signin.ConnectionMethod("ldap", id.String())
		assert.False(t, ok)
	})

	t.Run("ConnectionMethodOf finds a connection's method", func(t *testing.T) {
		i, m := getInstance(t)
		c := connection(m, true)
		method, err := i.ConnectionMethodOf(t.Context(), c.ID)
		require.NoError(t, err)
		assert.Equal(t, connections.Method(c), method)

		unknown := types.NewIDV7Random()
		m.conns.EXPECT().
			GetByID(mock.Anything, unknown).
			Return(connections.Connection{}, connections.ErrNoSuchConnection)
		_, err = i.ConnectionMethodOf(t.Context(), unknown)
		require.ErrorIs(t, err, signin.ErrNotAllowed)
	})
}

func TestInstance_CheckSession(t *testing.T) {
	ws := func(m *mocks) types.NullIDV7 { return types.NewNullIDV7FromIDV7(&m.ws) }

	t.Run("other methods pass", func(t *testing.T) {
		i, m := getInstance(t)
		require.NoError(t, i.CheckSession(t.Context(), types.NewIDV7Random(), ws(m), "password"))
	})

	t.Run("a connection that no longer signs in revokes the session", func(t *testing.T) {
		i, m := getInstance(t)
		c := connection(m, false)
		err := i.CheckSession(t.Context(), types.NewIDV7Random(), ws(m), connections.Method(c))
		require.ErrorIs(t, err, signin.ErrSessionRevoked)
	})

	t.Run("a refresh token the provider refuses revokes the session", func(t *testing.T) {
		i, m := getInstance(t)
		c := connection(m, true)
		user := types.NewIDV7Random()
		expectRefreshToken(t, m, user, connections.Method(c), "rt-1")
		m.idp.SetRefreshToken("", true)

		err := i.CheckSession(t.Context(), user, ws(m), connections.Method(c))
		require.ErrorIs(t, err, signin.ErrSessionRevoked)
		assert.Equal(t, "rt-1", m.idp.TokenForm().Get("refresh_token"))
	})

	t.Run("a rotated refresh token is kept", func(t *testing.T) {
		i, m := getInstance(t)
		c := connection(m, true)
		user := types.NewIDV7Random()
		id := expectRefreshToken(t, m, user, connections.Method(c), "rt-1")
		m.idp.SetRefreshToken("rt-2", false)
		m.write.ExpectExec("-- name: SetAuthIdentityRefreshToken").WithArgs(id, pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))

		require.NoError(t, i.CheckSession(t.Context(), user, ws(m), connections.Method(c)))
	})

	t.Run("an identity without a refresh token passes", func(t *testing.T) {
		i, m := getInstance(t)
		c := connection(m, true)
		user := types.NewIDV7Random()
		m.read.ExpectQuery("-- name: SelectAuthIdentityByUserProvider").WithArgs(user, connections.Method(c)).
			WillReturnRows(pgxmock.NewRows(identityColumns).AddRow(types.NewIDV7Random(), user, connections.Method(c),
				"sso-1", types.NewNullIDV7FromIDV7(&c.ID), "foo@bar.com", time.Now(), db.FromTimePTR(nil),
				db.NullString("")))

		require.NoError(t, i.CheckSession(t.Context(), user, ws(m), connections.Method(c)))
	})
}

// connection is an OpenID Connect connection of the test workspace, at the
// fake provider, which can sign in when usable.
func connection(m *mocks, usable bool) connections.Connection {
	c := connections.Connection{
		ID:        types.NewIDV7Random(),
		Workspace: m.ws,
		Kind:      connections.KindOIDC,
		Name:      "Acme SSO",
		Enabled:   usable,
		OIDC:      &connections.OIDCConfig{Issuer: m.idp.Issuer, ClientID: "client-id", ClientSecret: "secret"},
	}
	m.conns.EXPECT().GetByID(mock.Anything, c.ID).Return(c, nil).Maybe()
	m.conns.EXPECT().MethodAllowed(mock.Anything, m.ws, connections.Method(c)).Return(usable, nil).Maybe()
	m.wsSettings.On("EmailAllowed", mock.Anything, mock.Anything, mock.Anything).Return(true, nil).Maybe()
	return c
}

// expectRefreshToken makes the identity of user at method hold a refresh
// token, encrypted.
func expectRefreshToken(t *testing.T, m *mocks, user types.IDV7, method, token string) types.IDV7 {
	t.Helper()
	enc, err := sealed.Seal(testKey, []byte(token))
	require.NoError(t, err)
	id := types.NewIDV7Random()
	_, connID, _ := connections.ParseMethod(method)
	m.read.ExpectQuery("-- name: SelectAuthIdentityByUserProvider").WithArgs(user, method).
		WillReturnRows(pgxmock.NewRows(identityColumns).AddRow(id, user, method, "sso-1",
			types.NewNullIDV7FromIDV7(&connID), "foo@bar.com", time.Now(), db.FromTimePTR(nil), db.FromString(enc)))
	return id
}
