package connections

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/crewjam/saml"
	"github.com/crewjam/saml/samlsp"
)

const (
	// MaxSAMLMetadata is the largest SAML metadata kept or read.
	MaxSAMLMetadata = 256 << 10
	// keyPairValidity is how long a SAML connection's certificate is valid.
	keyPairValidity = 20 * 365 * 24 * time.Hour
)

// SAMLConfig is the configuration of a SAML connection: the identity
// provider's metadata, at MetadataURL (read again every hour, so that its
// certificates can rotate) or given as MetadataXML, and the connection's
// own key pair, which signs its requests and decrypts encrypted
// assertions.
type SAMLConfig struct {
	MetadataURL string `json:"metadata_url,omitempty"`
	MetadataXML string `json:"metadata_xml,omitempty"`
	// EmailAttribute is the assertion attribute holding the user's email;
	// empty looks for the usual ones, then the NameID.
	EmailAttribute string `json:"email_attribute,omitempty"`
	// SPKey and SPCert are the connection's key pair, in PEM, created
	// with it and never changed.
	SPKey  string `json:"sp_key"`
	SPCert string `json:"sp_cert"`
}

// KeyPair returns the connection's key pair.
func (c SAMLConfig) KeyPair() (*rsa.PrivateKey, *x509.Certificate, error) {
	keyBlock, _ := pem.Decode([]byte(c.SPKey))
	certBlock, _ := pem.Decode([]byte(c.SPCert))
	if keyBlock == nil || certBlock == nil {
		return nil, nil, errors.New("the SAML key pair is not valid PEM")
	}
	key, err := x509.ParsePKCS1PrivateKey(keyBlock.Bytes)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to parse the SAML key: %w", err)
	}
	cert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to parse the SAML certificate: %w", err)
	}
	return key, cert, nil
}

// ParseSAMLMetadata reads the metadata of a SAML identity provider: it
// must have a single sign-on service on the HTTP-Redirect binding and a
// signing certificate.
func ParseSAMLMetadata(data []byte) (*saml.EntityDescriptor, error) {
	if len(data) == 0 || len(data) > MaxSAMLMetadata {
		return nil, errors.New("empty or too large SAML metadata")
	}
	ed, err := samlsp.ParseMetadata(data)
	if err != nil {
		return nil, fmt.Errorf("failed to parse the SAML metadata: %w", err)
	}
	redirect, signing := false, false
	for _, idp := range ed.IDPSSODescriptors {
		for _, sso := range idp.SingleSignOnServices {
			redirect = redirect || sso.Binding == saml.HTTPRedirectBinding && sso.Location != ""
		}
		for _, kd := range idp.KeyDescriptors {
			signing = signing || kd.Use != "encryption" && len(kd.KeyInfo.X509Data.X509Certificates) > 0
		}
	}
	if !redirect {
		return nil, errors.New("the SAML metadata has no single sign-on service on the HTTP-Redirect binding")
	}
	if !signing {
		return nil, errors.New("the SAML metadata has no signing certificate")
	}
	return ed, nil
}

// FetchSAMLMetadata reads SAML metadata at a URL.
func FetchSAMLMetadata(ctx context.Context, url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, discoveryTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("failed to build the metadata request: %w", err)
	}
	resp, err := (&http.Client{Timeout: discoveryTimeout}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to fetch %s: status %d", url, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxSAMLMetadata+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", url, err)
	}
	return data, nil
}

// attributeName is an assertion attribute's name: printable characters.
var attributeName = regexp.MustCompile(`^[\x20-\x7e]{1,256}$`)

// applySAML applies a change to a SAML configuration; the key pair stays.
func applySAML(cfg *SAMLConfig, p SAMLConfig) {
	cfg.MetadataURL = strings.TrimSpace(p.MetadataURL)
	cfg.MetadataXML = strings.TrimSpace(p.MetadataXML)
	cfg.EmailAttribute = strings.TrimSpace(p.EmailAttribute)
}

// validateSAML checks a SAML configuration: its metadata at a
// [providerURL], query allowed (Entra ID's carries the application), or
// given whole, one of them only.
func validateSAML(cfg SAMLConfig) error {
	switch {
	case cfg.MetadataURL == "" && cfg.MetadataXML == "",
		cfg.MetadataURL != "" && cfg.MetadataXML != "",
		cfg.MetadataURL != "" && (len(cfg.MetadataURL) > 2048 || !providerURL(cfg.MetadataURL, true)):
		return &ConfigError{Field: "saml.metadata_url", Err: ErrInvalidConfig}
	case len(cfg.MetadataXML) > MaxSAMLMetadata:
		return &ConfigError{Field: "saml.metadata_xml", Err: ErrInvalidConfig}
	case cfg.EmailAttribute != "" && !attributeName.MatchString(cfg.EmailAttribute):
		return &ConfigError{Field: "saml.email_attribute", Err: ErrInvalidConfig}
	}
	return nil
}

// newKeyPair creates the key pair of a SAML connection: an RSA key and its
// self-signed certificate, in PEM.
func newKeyPair() (string, string, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return "", "", fmt.Errorf("failed to create the SAML key: %w", err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return "", "", fmt.Errorf("failed to create the SAML certificate's serial: %w", err)
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "BusyPeople SAML"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(keyPairValidity),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return "", "", fmt.Errorf("failed to create the SAML certificate: %w", err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	return string(keyPEM), string(certPEM), nil
}
