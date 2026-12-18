package testhelpers

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"encoding/xml"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/beevik/etree"
	"github.com/crewjam/saml"
	"github.com/stretchr/testify/require"
)

// FakeSAMLIdP is a fake SAML identity provider for tests: it serves its
// metadata at /metadata, and answers the authentication requests of the
// service provider a test sets with a signed response.
type FakeSAMLIdP struct {
	Server *httptest.Server
	IDP    *saml.IdentityProvider

	mtx sync.Mutex
	sp  *saml.EntityDescriptor
}

// NewFakeSAMLIdP starts a fake SAML identity provider, stopped with the
// test.
func NewFakeSAMLIdP(t testing.TB) *FakeSAMLIdP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "Fake SAML IdP"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	cert, err := x509.ParseCertificate(der)
	require.NoError(t, err)

	f := &FakeSAMLIdP{}
	mux := http.NewServeMux()
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Server.Close)
	base, err := url.Parse(f.Server.URL)
	require.NoError(t, err)
	f.IDP = &saml.IdentityProvider{
		Key:                     key,
		Certificate:             cert,
		MetadataURL:             *base.JoinPath("metadata"),
		SSOURL:                  *base.JoinPath("sso"),
		ServiceProviderProvider: f,
	}
	mux.HandleFunc("/metadata", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/samlmetadata+xml")
		_, _ = w.Write(f.MetadataXML(t))
	})
	return f
}

// SAMLKeyPair is a SAML connection's key pair, in PEM, as the
// connections package creates it.
func SAMLKeyPair(t testing.TB) (string, string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "BusyPeople SAML"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	return string(keyPEM), string(certPEM)
}

// MetadataURL is where its metadata is served.
func (f *FakeSAMLIdP) MetadataURL() string {
	return f.Server.URL + "/metadata"
}

// MetadataXML is its metadata.
func (f *FakeSAMLIdP) MetadataXML(t testing.TB) []byte {
	t.Helper()
	out, err := xml.Marshal(f.IDP.Metadata())
	require.NoError(t, err)
	return out
}

// SetServiceProvider sets the metadata of the service provider it answers.
func (f *FakeSAMLIdP) SetServiceProvider(t testing.TB, metadata []byte) {
	t.Helper()
	var ed saml.EntityDescriptor
	require.NoError(t, xml.Unmarshal(metadata, &ed))
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.sp = &ed
}

// GetServiceProvider returns the service provider a test set.
func (f *FakeSAMLIdP) GetServiceProvider(_ *http.Request, id string) (*saml.EntityDescriptor, error) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	if f.sp == nil || f.sp.EntityID != id {
		return nil, os.ErrNotExist
	}
	return f.sp, nil
}

// Respond answers the authentication request of redirect (the URL the
// service provider sent the browser to) for session, and returns the
// SAMLResponse and RelayState the browser posts back.
func (f *FakeSAMLIdP) Respond(t testing.TB, redirect string, session saml.Session) (string, string) {
	t.Helper()
	req, err := saml.NewIdpAuthnRequest(
		f.IDP,
		httptest.NewRequestWithContext(t.Context(), http.MethodGet, redirect, http.NoBody),
	)
	require.NoError(t, err)
	require.NoError(t, req.Validate())
	if session.CreateTime.IsZero() {
		session.CreateTime = time.Now()
	}
	require.NoError(t, saml.DefaultAssertionMaker{}.MakeAssertion(req, &session))
	require.NoError(t, req.MakeAssertionEl())
	require.NoError(t, req.MakeResponse())
	doc := etree.NewDocument()
	doc.SetRoot(req.ResponseEl)
	out, err := doc.WriteToBytes()
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(out), req.RelayState
}
