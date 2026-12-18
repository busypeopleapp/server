package connections_test

import (
	"encoding/xml"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/crewjam/saml"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/connections"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func TestInstance_CreateSAML(t *testing.T) {
	idp := testhelpers.NewFakeSAMLIdP(t)
	metadata := string(idp.MetadataXML(t))
	params := func() connections.Params {
		return connections.Params{
			Kind: connections.KindSAML, Name: new("Acme SAML"), Enabled: new(true),
			SAML: &connections.SAMLConfig{MetadataURL: "https://idp.example.com/metadata?appid=1"},
		}
	}
	expectInsert := func(t *testing.T, m *mocks, enabled bool) {
		t.Helper()
		m.write.ExpectQuery("-- name: CountSSOConnections").WithArgs(m.ws).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(0)))
		m.write.ExpectQuery("-- name: InsertSSOConnection").
			WithArgs(m.ws, connections.KindSAML, "Acme SAML", pgxmock.AnyArg(), enabled).
			WillReturnRows(pgxmock.NewRows(columns).AddRow(row(t, samlConnection(t, m, enabled))...))
		m.expectLog(repository.AdminLogActionCreate)
	}

	t.Run("adds a connection with its own key pair, once its metadata is read", func(t *testing.T) {
		i, m := getInstance(t)
		m.allow(true, true)
		m.discoverer.EXPECT().SAMLMetadata(mock.Anything, "https://idp.example.com/metadata?appid=1").
			Return([]byte(metadata), nil).Once()
		expectInsert(t, m, true)

		got, err := i.Create(t.Context(), m.ws, params(), m.admin)
		require.NoError(t, err)
		require.NotNil(t, got.SAML)
		assert.Nil(t, got.OIDC)
		key, cert, err := got.SAML.KeyPair()
		require.NoError(t, err)
		assert.True(t, key.PublicKey.Equal(cert.PublicKey))
	})

	t.Run("takes the metadata whole", func(t *testing.T) {
		i, m := getInstance(t)
		p := params()
		p.Enabled, p.SAML = nil, &connections.SAMLConfig{MetadataXML: metadata}
		expectInsert(t, m, false)

		got, err := i.Create(t.Context(), m.ws, p, m.admin)
		require.NoError(t, err)
		assert.Equal(t, metadata, got.SAML.MetadataXML)
	})

	t.Run("metadata that cannot be fetched is refused", func(t *testing.T) {
		i, m := getInstance(t)
		m.allow(true, true)
		m.discoverer.EXPECT().SAMLMetadata(mock.Anything, mock.Anything).Return(nil, errors.New("boom")).Once()
		_, err := i.Create(t.Context(), m.ws, params(), m.admin)
		require.ErrorIs(t, err, connections.ErrMetadata)
		configErr, ok := errors.AsType[*connections.ConfigError](err)
		require.True(t, ok)
		assert.Equal(t, "saml.metadata_url", configErr.Field)
	})

	t.Run("nor metadata that is not an identity provider's", func(t *testing.T) {
		i, m := getInstance(t)
		p := params()
		p.Enabled, p.SAML = nil, &connections.SAMLConfig{MetadataXML: "<nope/>"}
		_, err := i.Create(t.Context(), m.ws, p, m.admin)
		require.ErrorIs(t, err, connections.ErrMetadata)
		configErr, ok := errors.AsType[*connections.ConfigError](err)
		require.True(t, ok)
		assert.Equal(t, "saml.metadata_xml", configErr.Field)
	})

	t.Run("the instance can turn SAML off", func(t *testing.T) {
		i, m := getInstance(t)
		m.allow(true, false)
		_, err := i.Create(t.Context(), m.ws, params(), m.admin)
		require.ErrorIs(t, err, connections.ErrOffOnInstance)
	})

	for name, tc := range map[string]struct {
		field  string
		change func(p *connections.Params)
	}{
		"no metadata": {"saml.metadata_url", func(p *connections.Params) { p.SAML.MetadataURL = "" }},
		"both":        {"saml.metadata_url", func(p *connections.Params) { p.SAML.MetadataXML = "<x/>" }},
		"plain HTTP": {"saml.metadata_url", func(p *connections.Params) {
			p.SAML.MetadataURL = "http://idp.example.com/metadata"
		}},
		"email attribute": {"saml.email_attribute", func(p *connections.Params) {
			p.SAML.EmailAttribute = "bad\nattribute"
		}},
		"OpenID Connect configuration": {"oidc", func(p *connections.Params) { p.OIDC = &connections.OIDCConfig{} }},
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			i, m := getInstance(t)
			p := params()
			tc.change(&p)
			_, err := i.Create(t.Context(), m.ws, p, m.admin)
			configErr, ok := errors.AsType[*connections.ConfigError](err)
			require.True(t, ok, err)
			assert.Equal(t, tc.field, configErr.Field)
		})
	}
}

func TestInstance_UpdateSAML(t *testing.T) {
	t.Run("keeps the key pair, and known metadata is not read again", func(t *testing.T) {
		i, m := getInstance(t)
		c := samlConnection(t, m, false)
		expectGet(t, m.read, c)
		m.write.ExpectQuery("-- name: UpdateSSOConnection").
			WithArgs("Renamed", pgxmock.AnyArg(), false, c.ID, m.ws).
			WillReturnRows(pgxmock.NewRows(columns).AddRow(row(t, c)...))
		m.expectLog(repository.AdminLogActionUpdate)

		got, err := i.Update(t.Context(), m.ws, c.ID, connections.Params{
			Name: new("Renamed"),
			SAML: &connections.SAMLConfig{MetadataURL: c.SAML.MetadataURL, EmailAttribute: "mail", SPKey: "x"},
		}, m.admin)
		require.NoError(t, err)
		assert.Equal(t, c.SAML.SPKey, got.SAML.SPKey)
		assert.Equal(t, c.SAML.SPCert, got.SAML.SPCert)
		assert.Equal(t, "mail", got.SAML.EmailAttribute)
	})

	t.Run("lists it with its configuration", func(t *testing.T) {
		i, m := getInstance(t)
		c := samlConnection(t, m, true)
		m.read.ExpectQuery("-- name: SelectSSOConnections").WithArgs(m.ws).
			WillReturnRows(pgxmock.NewRows(columns).AddRow(row(t, c)...))

		list, err := i.List(t.Context(), m.ws)
		require.NoError(t, err)
		require.Len(t, list, 1)
		require.NotNil(t, list[0].SAML)
		assert.Equal(t, c.SAML.MetadataURL, list[0].SAML.MetadataURL)
	})
}

func TestParseSAMLMetadata(t *testing.T) {
	idp := testhelpers.NewFakeSAMLIdP(t)

	t.Run("reads an identity provider's metadata", func(t *testing.T) {
		ed, err := connections.ParseSAMLMetadata(idp.MetadataXML(t))
		require.NoError(t, err)
		assert.Equal(t, idp.MetadataURL(), ed.EntityID)
	})

	t.Run("needs a signing certificate and the HTTP-Redirect binding", func(t *testing.T) {
		for name, change := range map[string]func(d *saml.IDPSSODescriptor){
			"no certificate": func(d *saml.IDPSSODescriptor) { d.KeyDescriptors = nil },
			"no redirect": func(d *saml.IDPSSODescriptor) {
				d.SingleSignOnServices = []saml.Endpoint{{Binding: saml.HTTPPostBinding, Location: "https://x"}}
			},
		} {
			ed := idp.IDP.Metadata()
			change(&ed.IDPSSODescriptors[0])
			data, err := xml.Marshal(ed)
			require.NoError(t, err)
			_, err = connections.ParseSAMLMetadata(data)
			require.Error(t, err, name)
		}
	})
}

func TestHTTPDiscoverer_SAMLMetadata(t *testing.T) {
	idp := testhelpers.NewFakeSAMLIdP(t)
	data, err := connections.HTTPDiscoverer{}.SAMLMetadata(t.Context(), idp.MetadataURL())
	require.NoError(t, err)
	ed, err := connections.ParseSAMLMetadata(data)
	require.NoError(t, err)
	assert.Equal(t, idp.MetadataURL(), ed.EntityID)

	missing := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(missing.Close)
	_, err = connections.FetchSAMLMetadata(t.Context(), missing.URL)
	require.Error(t, err)
}

// samlConnection is a SAML connection of the test workspace.
func samlConnection(t *testing.T, m *mocks, enabled bool) connections.Connection {
	t.Helper()
	key, cert := testhelpers.SAMLKeyPair(t)
	return connections.Connection{
		ID: types.NewIDV7Random(), Workspace: m.ws, Kind: connections.KindSAML, Name: "Acme SAML", Enabled: enabled,
		SAML: &connections.SAMLConfig{MetadataURL: "https://idp.example.com/metadata", SPKey: key, SPCert: cert},
	}
}
