package signin_test

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/crewjam/saml"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/connections"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/signin"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func TestInstance_SAML(t *testing.T) {
	persistent := string(saml.PersistentNameIDFormat)

	t.Run("serves the connection's metadata", func(t *testing.T) {
		i, m := getInstance(t)
		c, _ := samlConnection(t, i, m, "")
		method := connections.Method(c)

		md, err := i.SAMLMetadata(t.Context(), c.ID)
		require.NoError(t, err)
		base := apiURL + "/auth/saml/" + c.ID.String()
		assert.Contains(t, string(md), `entityID="`+base+`/metadata"`)
		assert.Contains(t, string(md), `Location="`+base+`/acs"`)
		assert.Contains(t, string(md), `use="encryption"`)
		assert.Equal(t, base+"/acs", i.CallbackURL(method))
		assert.Equal(t, base+"/metadata", i.SAMLMetadataURL(method))
	})

	t.Run("an OpenID Connect connection has no SAML metadata", func(t *testing.T) {
		i, m := getInstance(t)
		c := connection(m, true)
		_, err := i.SAMLMetadata(t.Context(), c.ID)
		require.ErrorIs(t, err, signin.ErrNotSAML)
	})

	t.Run("starts at the identity provider with a signed request", func(t *testing.T) {
		i, m := getInstance(t)
		c, idp := samlConnection(t, i, m, "")

		s := start(t, i, m, signin.StartParams{Provider: connections.Method(c)})
		assert.True(t, strings.HasPrefix(s.URL, idp.Server.URL+"/sso?"), s.URL)
		assert.NotEmpty(t, s.query.Get("SAMLRequest"))
		assert.NotEmpty(t, s.query.Get("RelayState"))
		assert.NotEmpty(t, s.query.Get("Signature"))
	})

	t.Run("a first sign-in on a verified domain links the identity", func(t *testing.T) {
		i, m := getInstance(t)
		c, idp := samlConnection(t, i, m, "")
		method := connections.Method(c)
		usr := account(t, m, true)
		m.domains.EXPECT().Covers(mock.Anything, m.ws, "foo@bar.com").Return(true, nil)

		s := start(t, i, m, signin.StartParams{Provider: method})
		expectNoIdentity(m, method, "saml-1")
		got := samlCallback(t, i, idp, method, s, saml.Session{
			NameID: "saml-1", NameIDFormat: persistent, UserEmail: "Foo@Bar.com",
			AuthnContextClassRef: "http://schemas.microsoft.com/claims/multipleauthn",
		})
		require.NotEmpty(t, got.Get("code"), got.Encode())
		assert.Equal(t, method, got.Get("provider"))

		connID := types.NewNullIDV7FromIDV7(&c.ID)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertAuthIdentity").
			WithArgs(usr.ID(), method, "saml-1", "foo@bar.com", connID, pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows(identityColumns).AddRow(types.NewIDV7Random(), usr.ID(),
				method, "saml-1", connID, "foo@bar.com", time.Now(), db.FromTimePTR(nil), db.NullString("")))
		m.write.ExpectCommit()
		sent := expectMail(m, usr.ID(), "sign_in_method_linked")

		signed, err := i.TradeSignIn(t.Context(), got.Get("code"), types.NewNullIDV7FromIDV7(&m.ws))
		require.NoError(t, err)
		assert.Equal(t, method, signed.Provider)
		assert.True(t, signed.MFA)
		assert.Equal(t, "You can now sign in with Acme SAML.", sent().Data.Lead)
	})

	t.Run("reads the email from the connection's attribute", func(t *testing.T) {
		i, m := getInstance(t)
		c, idp := samlConnection(t, i, m, "corpEmail")
		method := connections.Method(c)
		m.domains.EXPECT().Covers(mock.Anything, m.ws, "foo@bar.com").Return(false, nil)

		s := start(t, i, m, signin.StartParams{Provider: method})
		expectNoIdentity(m, method, "saml-1")
		got := samlCallback(t, i, idp, method, s, saml.Session{
			NameID: "saml-1", NameIDFormat: persistent, UserEmail: "other@example.com",
			CustomAttributes: []saml.Attribute{{
				Name: "corpEmail", Values: []saml.AttributeValue{{Type: "xs:string", Value: "foo@bar.com"}},
			}},
		})
		assert.Equal(t, signin.ErrorDomainNotVerified, got.Get("error"))
	})

	t.Run("a transient NameID is refused", func(t *testing.T) {
		i, m := getInstance(t)
		c, idp := samlConnection(t, i, m, "")
		method := connections.Method(c)

		s := start(t, i, m, signin.StartParams{Provider: method})
		got := samlCallback(t, i, idp, method, s, saml.Session{
			NameID: "abc", NameIDFormat: string(saml.TransientNameIDFormat), UserEmail: "foo@bar.com",
		})
		assert.Equal(t, signin.ErrorProviderError, got.Get("error"))
	})

	t.Run("a response another identity provider signed is refused", func(t *testing.T) {
		i, m := getInstance(t)
		c, _ := samlConnection(t, i, m, "")
		method := connections.Method(c)
		other := testhelpers.NewFakeSAMLIdP(t)
		md, err := i.SAMLMetadata(t.Context(), c.ID)
		require.NoError(t, err)
		other.SetServiceProvider(t, md)

		s := start(t, i, m, signin.StartParams{Provider: method})
		u, err := url.Parse(s.URL)
		require.NoError(t, err)
		other.IDP.SSOURL = *u
		other.IDP.SSOURL.RawQuery = ""
		got := samlCallback(t, i, other, method, s, saml.Session{
			NameID: "saml-1", NameIDFormat: persistent, UserEmail: "foo@bar.com",
		})
		assert.Equal(t, signin.ErrorProviderError, got.Get("error"))
	})

	t.Run("a response is used once", func(t *testing.T) {
		i, m := getInstance(t)
		c, idp := samlConnection(t, i, m, "")
		method := connections.Method(c)
		m.domains.EXPECT().Covers(mock.Anything, m.ws, "foo@bar.com").Return(false, nil)

		s := start(t, i, m, signin.StartParams{Provider: method})
		response, relay := idp.Respond(t, s.URL, saml.Session{
			NameID: "saml-1", NameIDFormat: persistent, UserEmail: "foo@bar.com",
		})
		expectNoIdentity(m, method, "saml-1")
		p := signin.CallbackParams{State: relay, SAMLResponse: response, Cookie: s.Cookie}
		_, err := i.Callback(t.Context(), method, p)
		require.NoError(t, err)
		_, err = i.Callback(t.Context(), method, p)
		var flowErr *signin.FlowError
		require.ErrorAs(t, err, &flowErr)
		assert.Equal(t, signin.ErrorStateExpired, flowErr.Code)
	})

	t.Run("lists the connection on the login page", func(t *testing.T) {
		i, m := getInstance(t)
		c, _ := samlConnection(t, i, m, "")
		m.conns.EXPECT().Usable(mock.Anything, m.ws).Return([]connections.Connection{c}, nil)

		list, err := i.WorkspaceConnections(t.Context(), m.ws)
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, connections.KindSAML, list[0].Kind)
		assert.Equal(t, apiURL+"/auth/saml/"+c.ID.String()+"/start?workspace="+m.ws.String(), list[0].StartURL)
	})

	t.Run("a SAML session has no refresh check", func(t *testing.T) {
		i, m := getInstance(t)
		c, _ := samlConnection(t, i, m, "")
		method := connections.Method(c)
		user := types.NewIDV7Random()
		m.read.ExpectQuery("-- name: SelectAuthIdentityByUserProvider").WithArgs(user, method).
			WillReturnRows(pgxmock.NewRows(identityColumns).AddRow(types.NewIDV7Random(), user, method,
				"saml-1", types.NewNullIDV7FromIDV7(&c.ID), "foo@bar.com", time.Now(), db.FromTimePTR(nil),
				db.NullString("")))

		require.NoError(t, i.CheckSession(t.Context(), user, types.NewNullIDV7FromIDV7(&m.ws), method))
	})
}

// samlConnection is a SAML connection of the test workspace that can sign
// in, at a fake identity provider, which knows the connection's metadata;
// it reads the email from attr when set.
func samlConnection(
	t *testing.T,
	i *signin.Instance,
	m *mocks,
	attr string,
) (connections.Connection, *testhelpers.FakeSAMLIdP) {
	t.Helper()
	idp := testhelpers.NewFakeSAMLIdP(t)
	key, cert := testhelpers.SAMLKeyPair(t)
	c := connections.Connection{
		ID:        types.NewIDV7Random(),
		Workspace: m.ws,
		Kind:      connections.KindSAML,
		Name:      "Acme SAML",
		Enabled:   true,
		SAML: &connections.SAMLConfig{
			MetadataURL: idp.MetadataURL(), EmailAttribute: attr, SPKey: key, SPCert: cert,
		},
	}
	m.conns.EXPECT().GetByID(mock.Anything, c.ID).Return(c, nil).Maybe()
	m.conns.EXPECT().MethodAllowed(mock.Anything, m.ws, connections.Method(c)).Return(true, nil).Maybe()
	m.wsSettings.On("EmailAllowed", mock.Anything, mock.Anything, mock.Anything).Return(true, nil).Maybe()
	md, err := i.SAMLMetadata(t.Context(), c.ID)
	require.NoError(t, err)
	idp.SetServiceProvider(t, md)
	return c, idp
}

// samlCallback answers a sign-in as the identity provider, for session,
// and returns the web app's callback parameters.
func samlCallback(
	t *testing.T,
	i *signin.Instance,
	idp *testhelpers.FakeSAMLIdP,
	method string,
	s started,
	session saml.Session,
) url.Values {
	t.Helper()
	response, relay := idp.Respond(t, s.URL, session)
	require.Equal(t, s.query.Get("RelayState"), relay)
	redirect, err := i.Callback(t.Context(), method, signin.CallbackParams{
		State: relay, SAMLResponse: response, Cookie: s.Cookie,
	})
	require.NoError(t, err)
	u, err := url.Parse(redirect)
	require.NoError(t, err)
	require.Equal(t, webCallback, u.Scheme+"://"+u.Host+u.Path)
	return u.Query()
}
