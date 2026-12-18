package signin

import (
	"context"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/crewjam/saml"
	dsig "github.com/russellhaering/goxmldsig"

	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/connections"
	"busypeople.tech/server/pkg/types"
)

// SAMLPath is where the routes of the workspaces' SAML connections live,
// on the API: `/auth/saml/<connection>/start`, `/acs` (the assertion
// consumer service) and `/metadata` (the connection's metadata, whose URL
// is also its entity ID).
const SAMLPath = Path + "/saml"

// ErrNotSAML is a connection that is not a SAML one.
var ErrNotSAML = errors.New("not a SAML connection")

// SAMLMetadataURL is where a SAML connection's metadata is served: its
// entity ID too.
func (i *Instance) SAMLMetadataURL(method string) string {
	return i.routeBase(method) + "/metadata"
}

// SAMLMetadata is the metadata of a SAML connection, for its identity
// provider: its entity ID, assertion consumer service and certificate.
func (i *Instance) SAMLMetadata(ctx context.Context, id types.IDV7) ([]byte, error) {
	c, err := i.connections.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if c.SAML == nil {
		return nil, ErrNotSAML
	}
	sp, err := i.samlSP(ctx, c, false)
	if err != nil {
		return nil, err
	}
	out, err := xml.MarshalIndent(sp.Metadata(), "", "  ")
	if err != nil {
		return nil, fmt.Errorf("failed to encode the SAML metadata: %w", err)
	}
	return append([]byte(xml.Header), out...), nil
}

// samlMFAClasses are the authentication context classes that say a second
// factor was checked.
var samlMFAClasses = map[string]bool{
	"http://schemas.microsoft.com/claims/multipleauthn":                  true,
	"urn:oasis:names:tc:SAML:2.0:ac:classes:MobileTwoFactorContract":     true,
	"urn:oasis:names:tc:SAML:2.0:ac:classes:MobileTwoFactorUnregistered": true,
	"urn:oasis:names:tc:SAML:2.0:ac:classes:TimeSyncToken":               true,
	"https://refeds.org/profile/mfa":                                     true,
}

// samlEmailAttributes are the attributes holding the email, without a
// configured one, matched by name or friendly name, case ignored.
var samlEmailAttributes = []string{
	claimEmail,
	"mail",
	"emailaddress",
	"http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress",
	"urn:oid:0.9.2342.19200300.100.1.3",
}

// samlAMRAttribute lists the authentication methods at Entra ID and ADFS.
const samlAMRAttribute = "http://schemas.microsoft.com/claims/authnmethodsreferences"

// isSAML tells whether a provider is a SAML connection's method.
func isSAML(provider string) bool {
	kind, _, ok := connections.ParseMethod(provider)
	return ok && kind == connections.KindSAML
}

// samlSP is the service provider of a SAML connection, knowing its
// identity provider with idp.
func (i *Instance) samlSP(ctx context.Context, c connections.Connection, idp bool) (*saml.ServiceProvider, error) {
	key, cert, err := c.SAML.KeyPair()
	if err != nil {
		return nil, err
	}
	method := connections.Method(c)
	metadataURL, err := url.Parse(i.SAMLMetadataURL(method))
	if err != nil {
		return nil, fmt.Errorf("failed to build the SAML metadata URL: %w", err)
	}
	acsURL, err := url.Parse(i.CallbackURL(method))
	if err != nil {
		return nil, fmt.Errorf("failed to build the SAML ACS URL: %w", err)
	}
	sp := &saml.ServiceProvider{
		EntityID:    metadataURL.String(),
		Key:         key,
		Certificate: cert,
		MetadataURL: *metadataURL,
		AcsURL:      *acsURL,
		// The identity provider's own choice, never transient: the NameID
		// finds the identity at the next sign-in. Keycloak needs it spelled.
		AuthnNameIDFormat:                saml.UnspecifiedNameIDFormat,
		SendUnspecifiedNameIDFormat:      true,
		SignatureMethod:                  dsig.RSASHA256SignatureMethod,
		AssertionConsumerServiceBindings: []string{saml.HTTPPostBinding},
		MetadataOmitValidUntil:           true,
	}
	if idp {
		if sp.IDPMetadata, err = i.samlIDP(ctx, *c.SAML); err != nil {
			return nil, err
		}
	}
	return sp, nil
}

// samlIDP is the metadata of a connection's identity provider.
func (i *Instance) samlIDP(ctx context.Context, cfg connections.SAMLConfig) (*saml.EntityDescriptor, error) {
	if cfg.MetadataURL == "" {
		ed, err := connections.ParseSAMLMetadata([]byte(cfg.MetadataXML))
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errProvider, err)
		}
		return ed, nil
	}
	return i.samlMetadata.get(ctx, cfg.MetadataURL)
}

// samlStart is where the browser goes to sign in at a SAML connection's
// identity provider, with an authentication request carrying state as its
// relay state, and the request's ID.
func (i *Instance) samlStart(ctx context.Context, method, state string) (string, string, error) {
	c, err := i.connection(ctx, method)
	if err != nil {
		return "", "", err
	}
	if c.SAML == nil {
		return "", "", ErrNotSAML
	}
	sp, err := i.samlSP(ctx, c, true)
	if err != nil {
		return "", "", err
	}
	req, err := sp.MakeAuthenticationRequest(
		sp.GetSSOBindingLocation(saml.HTTPRedirectBinding), saml.HTTPRedirectBinding, saml.HTTPPostBinding,
	)
	if err != nil {
		return "", "", fmt.Errorf("failed to build the SAML request: %w", err)
	}
	u, err := req.Redirect(state, sp)
	if err != nil {
		return "", "", fmt.Errorf("failed to build the SAML redirect: %w", err)
	}
	return u.String(), req.ID, nil
}

// samlIdentity checks the SAML response of a connection's identity
// provider: its signature, issuer, audience, destination, validity, that
// it answers requestID, and that its assertion was never used before. The
// NameID is the subject; the email comes from the connection's attribute,
// or the usual ones, or an email NameID.
func (i *Instance) samlIdentity(ctx context.Context, method, response, requestID string) (Identity, error) {
	c, err := i.connection(ctx, method)
	if err != nil {
		return Identity{}, err
	}
	if c.SAML == nil {
		return Identity{}, ErrNotSAML
	}
	raw, err := base64.StdEncoding.DecodeString(response)
	if err != nil || len(raw) == 0 {
		return Identity{}, fmt.Errorf("%w: no SAML response", errProvider)
	}
	sp, err := i.samlSP(ctx, c, true)
	if err != nil {
		return Identity{}, err
	}
	sp.ReplayCache = &replayCache{ctx: ctx, store: i.store}
	assertion, err := sp.ParseXMLResponse(raw, []string{requestID}, sp.AcsURL)
	if err != nil {
		if invalid, ok := errors.AsType[*saml.InvalidResponseError](err); ok && invalid.PrivateErr != nil {
			err = invalid.PrivateErr
		}
		return Identity{}, fmt.Errorf("%w: SAML response: %w", errProvider, err)
	}
	if assertion.Subject == nil || assertion.Subject.NameID == nil || assertion.Subject.NameID.Value == "" {
		return Identity{}, fmt.Errorf("%w: no NameID", errProvider)
	}
	nameID := assertion.Subject.NameID
	if nameID.Format == string(saml.TransientNameIDFormat) {
		return Identity{}, fmt.Errorf("%w: a transient NameID changes at each sign-in", errProvider)
	}
	return Identity{
		Provider: method,
		Subject:  nameID.Value,
		Email:    strings.ToLower(strings.TrimSpace(samlEmail(assertion, c.SAML.EmailAttribute))),
		MFA:      samlMFA(assertion),
	}, nil
}

// samlEmail is the email of an assertion: the attribute named attr, or
// without one the usual attributes, then a NameID that is an email.
func samlEmail(a *saml.Assertion, attr string) string {
	names := samlEmailAttributes
	if attr != "" {
		names = []string{attr}
	}
	for _, name := range names {
		if v := samlAttribute(a, name); len(v) > 0 {
			return v[0]
		}
	}
	nameID := a.Subject.NameID
	if attr == "" && (nameID.Format == string(saml.EmailAddressNameIDFormat) ||
		nameID.Format == string(saml.UnspecifiedNameIDFormat) || nameID.Format == "") &&
		strings.Contains(nameID.Value, "@") {
		return nameID.Value
	}
	return ""
}

// samlAttribute is the values of an assertion's attribute, found by name
// or friendly name, case ignored.
func samlAttribute(a *saml.Assertion, name string) []string {
	var out []string
	for _, st := range a.AttributeStatements {
		for _, at := range st.Attributes {
			if !strings.EqualFold(at.Name, name) && !strings.EqualFold(at.FriendlyName, name) {
				continue
			}
			for _, v := range at.Values {
				if s := strings.TrimSpace(v.Value); s != "" {
					out = append(out, s)
				}
			}
		}
	}
	return out
}

// samlMFA tells whether an assertion says a second factor was checked:
// its authentication context class, or the authentication methods Entra
// ID and ADFS list.
func samlMFA(a *saml.Assertion) bool {
	for _, st := range a.AuthnStatements {
		if ref := st.AuthnContext.AuthnContextClassRef; ref != nil && samlMFAClasses[strings.TrimSpace(ref.Value)] {
			return true
		}
	}
	for _, v := range samlAttribute(a, samlAMRAttribute) {
		if samlMFAClasses[v] {
			return true
		}
	}
	return false
}

// replayCache refuses an assertion used before, until it expires.
type replayCache struct {
	ctx   context.Context //nolint:containedctx // crewjam's interface takes none; one per request
	store cachestore.Storer
}

// Consume records an assertion's ID until it expires.
func (r *replayCache) Consume(id string, expires time.Time) error {
	ttl := max(time.Until(expires), time.Minute)
	if r.store.Incr(r.ctx, "signin_saml_assertion:"+hashToken(id), ttl) != 1 {
		return saml.ErrAssertionReplayed
	}
	return nil
}

// samlMetadataCache keeps the identity providers' metadata read at a URL
// an hour.
type samlMetadataCache struct {
	mtx sync.Mutex
	m   map[string]cachedSAMLMetadata
}

type cachedSAMLMetadata struct {
	ed      *saml.EntityDescriptor
	fetched time.Time
}

func newSAMLMetadataCache() *samlMetadataCache {
	return &samlMetadataCache{m: map[string]cachedSAMLMetadata{}}
}

// get returns the metadata at a URL, read at most an hour ago.
func (c *samlMetadataCache) get(ctx context.Context, metadataURL string) (*saml.EntityDescriptor, error) {
	c.mtx.Lock()
	cached, ok := c.m[metadataURL]
	c.mtx.Unlock()
	if ok && time.Since(cached.fetched) < time.Hour {
		return cached.ed, nil
	}
	data, err := connections.FetchSAMLMetadata(ctx, metadataURL)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errProvider, err)
	}
	ed, err := connections.ParseSAMLMetadata(data)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errProvider, err)
	}
	c.mtx.Lock()
	c.m[metadataURL] = cachedSAMLMetadata{ed: ed, fetched: time.Now()}
	c.mtx.Unlock()
	return ed, nil
}
