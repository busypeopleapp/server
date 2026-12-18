package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// Limits of a client's metadata.
const (
	// MaxRedirectURIs bounds the redirect URIs of a client.
	MaxRedirectURIs = 10
	// MaxURILength bounds each URI of a client.
	MaxURILength = 2048
	// MaxClientNameLength bounds a client's name, in characters.
	MaxClientNameLength = 200
	// metadataRefresh is how old a metadata document may get before it is
	// fetched again.
	metadataRefresh = 24 * time.Hour
	clientIDBytes   = 18
	secretBytes     = 32
)

// RegisterParams is a dynamic client registration (RFC 7591).
type RegisterParams struct {
	RedirectURIs []string `json:"redirect_uris"`
	Name         string   `json:"client_name"`
	URI          string   `json:"client_uri"`
	LogoURI      string   `json:"logo_uri"`
	// AuthMethod is `none` (the default), `client_secret_post` or
	// `client_secret_basic`.
	AuthMethod    string   `json:"token_endpoint_auth_method"`
	GrantTypes    []string `json:"grant_types"`
	ResponseTypes []string `json:"response_types"`
	Scope         string   `json:"scope"`
}

// metadataDocument is a Client ID Metadata Document.
type metadataDocument struct {
	RegisterParams

	ClientID string `json:"client_id"`
}

// RegisterClient registers a client and returns it, with its secret for a
// confidential one (shown once). Its logo is fetched in the background.
func (i *Instance) RegisterClient(ctx context.Context, params RegisterParams) (Client, string, error) {
	if params.AuthMethod == "" {
		params.AuthMethod = AuthNone
	}
	if err := validateMetadata(params); err != nil {
		return Client{}, "", err
	}
	clientID, err := randomToken(clientIDBytes)
	if err != nil {
		return Client{}, "", err
	}
	var secret string
	var secretHash []byte
	if params.AuthMethod != AuthNone {
		if secret, err = randomToken(secretBytes); err != nil {
			return Client{}, "", err
		}
		secretHash = hashToken(secret)
	}
	row, err := i.db.Write().GetRepository().InsertOAuthClient(ctx, &repository.InsertOAuthClientParams{
		ClientID:     clientID,
		AuthMethod:   params.AuthMethod,
		SecretHash:   secretHash,
		Name:         clientName(params),
		Uri:          db.NullString(params.URI),
		LogoUri:      db.NullString(params.LogoURI),
		RedirectUris: params.RedirectURIs,
	})
	if err != nil {
		i.logger.Warn("failed to register an oauth client", zap.Error(err))
		return Client{}, "", db.Error(err)
	}
	ServerClientsRegisteredTotal.Inc()
	c := clientFromDB(row)
	if logoSource(c) != "" {
		i.queueLogo(c.ID)
	}
	return c, secret, nil
}

// Client returns the client of a client id: a registered one, or, for an
// https URL, the client its metadata document describes (fetched, or
// fetched again once a day old).
func (i *Instance) Client(ctx context.Context, clientID string) (Client, error) {
	row, err := i.db.Read().GetRepository().SelectOAuthClientByClientID(ctx, clientID)
	switch {
	case err == nil && (!row.MetadataDocument || time.Since(row.FetchedAt.Time) < metadataRefresh):
		return clientFromDB(row), nil
	case err != nil && !db.IsErrNotFound(err):
		i.logger.Warn("failed to get an oauth client", zap.Error(err))
		return Client{}, db.Error(err)
	case !isMetadataURL(clientID):
		return Client{}, ErrInvalidClient
	}
	return i.fetchClient(ctx, clientID)
}

// ClientByID returns a client by its row id, with the hash of its logo.
func (i *Instance) ClientByID(ctx context.Context, id types.IDV7) (Client, error) {
	c, err := i.clientByID(ctx, id)
	if err != nil {
		return Client{}, err
	}
	i.withLogoState(ctx, &c)
	return c, nil
}

// AuthenticateClient returns the client of a client id when its secret is
// right: none for a public client, which may still send one.
func (i *Instance) AuthenticateClient(ctx context.Context, clientID, secret string) (Client, error) {
	if clientID == "" {
		return Client{}, fmt.Errorf("%w: client_id is missing", ErrInvalidClient)
	}
	c, err := i.Client(ctx, clientID)
	if err != nil {
		return Client{}, err
	}
	if c.AuthMethod == AuthNone {
		return c, nil
	}
	row, err := i.db.Read().GetRepository().SelectOAuthClient(ctx, c.ID)
	if err != nil {
		return Client{}, db.Error(err)
	}
	if secret == "" || subtle.ConstantTimeCompare(hashToken(secret), row.SecretHash) != 1 {
		return Client{}, fmt.Errorf("%w: wrong client secret", ErrInvalidClient)
	}
	return c, nil
}

// AllowsRedirect reports whether a client registered a redirect URI. A
// loopback one (http://127.0.0.1, [::1] or localhost) matches on any port
// (RFC 8252).
func (c Client) AllowsRedirect(uri string) bool {
	if slices.Contains(c.RedirectURIs, uri) {
		return true
	}
	u, err := url.Parse(uri)
	if err != nil || !isLoopback(u) || u.Fragment != "" {
		return false
	}
	for _, r := range c.RedirectURIs {
		ru, perr := url.Parse(r)
		if perr == nil && isLoopback(ru) && ru.Hostname() == u.Hostname() && ru.Path == u.Path &&
			ru.RawQuery == u.RawQuery {
			return true
		}
	}
	return false
}

// fetchClient reads a client's metadata document and keeps the client.
func (i *Instance) fetchClient(ctx context.Context, clientID string) (Client, error) {
	b, err := i.fetcher.Fetch(ctx, clientID)
	if err != nil {
		i.logger.Info("failed to fetch a client metadata document", zap.String("client_id", clientID), zap.Error(err))
		if errors.Is(err, ErrInvalidClient) {
			return Client{}, err
		}
		return Client{}, fmt.Errorf("%w: the metadata document could not be fetched", ErrInvalidClient)
	}
	var doc metadataDocument
	if err = json.Unmarshal(b, &doc); err != nil {
		return Client{}, fmt.Errorf("%w: the metadata document is not JSON", ErrInvalidClient)
	}
	if doc.ClientID != clientID {
		return Client{}, fmt.Errorf("%w: the metadata document is of another client_id", ErrInvalidClient)
	}
	if doc.AuthMethod != "" && doc.AuthMethod != AuthNone {
		return Client{}, fmt.Errorf("%w: a metadata document client is public", ErrInvalidClient)
	}
	doc.AuthMethod = AuthNone
	if err = validateMetadata(doc.RegisterParams); err != nil {
		return Client{}, fmt.Errorf("%w: %w", ErrInvalidClient, err)
	}
	row, err := i.db.Write().GetRepository().UpsertOAuthMetadataClient(ctx, &repository.UpsertOAuthMetadataClientParams{
		ClientID:     clientID,
		Name:         clientName(doc.RegisterParams),
		Uri:          db.NullString(doc.URI),
		LogoUri:      db.NullString(doc.LogoURI),
		RedirectUris: doc.RedirectURIs,
	})
	if err != nil {
		if db.IsErrNotFound(err) {
			return Client{}, ErrInvalidClient
		}
		i.logger.Warn("failed to keep an oauth client", zap.Error(err))
		return Client{}, db.Error(err)
	}
	c := clientFromDB(row)
	if logoSource(c) != "" {
		i.queueLogo(c.ID)
	}
	return c, nil
}

// validateMetadata checks a client's metadata.
func validateMetadata(p RegisterParams) error {
	if !slices.Contains(AuthMethods, p.AuthMethod) {
		return fmt.Errorf("%w: unsupported token_endpoint_auth_method", ErrInvalidClientMetadata)
	}
	if len(p.RedirectURIs) == 0 || len(p.RedirectURIs) > MaxRedirectURIs {
		return fmt.Errorf("%w: 1 to %d redirect_uris", ErrInvalidClientMetadata, MaxRedirectURIs)
	}
	for _, r := range p.RedirectURIs {
		if !validRedirectURI(r) {
			return fmt.Errorf(
				"%w: redirect_uris are https, loopback http or an app's own scheme",
				ErrInvalidClientMetadata,
			)
		}
	}
	// Other grant and response types a client asks for are left out, as RFC
	// 7591 allows: the registration answers with those it gets. It must
	// still ask for the only flow served, when it says what it asks for.
	if len(p.GrantTypes) > 0 && !slices.Contains(p.GrantTypes, "authorization_code") {
		return fmt.Errorf("%w: grant_types must include authorization_code", ErrInvalidClientMetadata)
	}
	if len(p.ResponseTypes) > 0 && !slices.Contains(p.ResponseTypes, "code") {
		return fmt.Errorf("%w: response_types must include code", ErrInvalidClientMetadata)
	}
	if utf8.RuneCountInString(p.Name) > MaxClientNameLength {
		return fmt.Errorf("%w: client_name too long", ErrInvalidClientMetadata)
	}
	for _, u := range []string{p.URI, p.LogoURI} {
		if u == "" {
			continue
		}
		if pu, err := url.Parse(u); err != nil || len(u) > MaxURILength || pu.Scheme != schemeHTTPS {
			return fmt.Errorf("%w: client_uri and logo_uri are https URLs", ErrInvalidClientMetadata)
		}
	}
	return nil
}

// validRedirectURI accepts an https URL, a loopback http one, or an app's
// own scheme (cursor://...), without fragment.
func validRedirectURI(r string) bool {
	if len(r) > MaxURILength {
		return false
	}
	u, err := url.Parse(r)
	if err != nil || u.Scheme == "" || u.Fragment != "" {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case schemeHTTPS:
		return u.Host != ""
	case schemeHTTP:
		return isLoopback(u)
	case "javascript", "data", "file", "vbscript", "blob", "about":
		return false
	default:
		return true
	}
}

// isLoopback reports whether a URL is a loopback http one.
func isLoopback(u *url.URL) bool {
	if u.Scheme != schemeHTTP {
		return false
	}
	host := u.Hostname()
	if host == "localhost" {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}

// isMetadataURL reports whether a client id is the URL of a metadata
// document: https, with a path.
func isMetadataURL(clientID string) bool {
	u, err := url.Parse(clientID)
	return err == nil && u.Scheme == schemeHTTPS && u.Host != "" && u.Path != "" && u.Path != "/" &&
		u.Fragment == "" && len(clientID) <= MaxURILength
}

// clientName is a client's name, or the host it sends the user back to.
func clientName(p RegisterParams) string {
	if name := strings.TrimSpace(p.Name); name != "" {
		return name
	}
	for _, s := range append([]string{p.URI}, p.RedirectURIs...) {
		if u, err := url.Parse(s); err == nil && u.Host != "" {
			return u.Hostname()
		}
	}
	return "OAuth client"
}

func clientFromDB(r *repository.OauthClient) Client {
	return Client{
		ID:               r.ID,
		ClientID:         r.ClientID,
		MetadataDocument: r.MetadataDocument,
		AuthMethod:       r.AuthMethod,
		Name:             r.Name,
		URI:              db.ToString(r.Uri),
		LogoURI:          db.ToString(r.LogoUri),
		RedirectURIs:     r.RedirectUris,
		CreatedAt:        r.CreatedAt,
	}
}

// randomToken returns n random bytes, base64url.
func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// hashToken is the SHA-256 kept of a token or secret.
func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
