package signin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"go.uber.org/zap"
	"golang.org/x/oauth2"

	"busypeople.tech/server/internal/pkg/connections"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/sealed"
	"busypeople.tech/server/pkg/types"
)

// SSOPath is where the sign-in routes of the workspaces' OpenID Connect
// connections live, on the API: `/auth/sso/<connection>/start` and
// `/auth/sso/<connection>/callback`; `/auth/sso/<connection>/link` serves
// every kind of connection.
const SSOPath = Path + "/sso"

// ErrSessionRevoked is a session of a connection the identity provider or
// the workspace no longer lets in.
var ErrSessionRevoked = errors.New("the identity provider no longer lets this session in")

// ConnectionStatus is a connection a workspace's login page offers. An
// LDAP connection has no StartURL: it signs in with the login form.
type ConnectionStatus struct {
	ID       types.IDV7
	Kind     string
	Name     string
	StartURL string
}

// ConnectionMethod is the sign-in method of the connection id of a kind
// (oidc, saml), when id is one.
func ConnectionMethod(kind, id string) (string, bool) {
	connID, err := types.NewIDV7(id)
	if err != nil || kind != connections.KindOIDC && kind != connections.KindSAML {
		return "", false
	}
	return kind + ":" + connID.String(), true
}

// ConnectionMethodOf is the sign-in method of a connection, whatever its
// kind: [ErrNotAllowed] when there is none.
func (i *Instance) ConnectionMethodOf(ctx context.Context, id types.IDV7) (string, error) {
	c, err := i.connections.GetByID(ctx, id)
	if errors.Is(err, connections.ErrNoSuchConnection) {
		return "", ErrNotAllowed
	}
	if err != nil {
		return "", err
	}
	return connections.Method(c), nil
}

// WorkspaceConnections lists the connections a workspace's members can
// sign in with, for its login page.
func (i *Instance) WorkspaceConnections(ctx context.Context, workspace types.IDV7) ([]ConnectionStatus, error) {
	list, err := i.connections.Usable(ctx, workspace)
	if err != nil {
		return nil, err
	}
	out := make([]ConnectionStatus, 0, len(list))
	for _, c := range list {
		s := ConnectionStatus{ID: c.ID, Kind: c.Kind, Name: c.Name}
		if c.Kind != connections.KindLDAP {
			s.StartURL = i.StartURL(connections.Method(c), workspace)
		}
		out = append(out, s)
	}
	return out, nil
}

// CheckSession checks again a session opened with a connection, at its
// refresh: the connection still signs in, and the identity provider still
// lets the user in (its refresh token still works; the directory still
// knows an LDAP user). A failed check is
// [ErrSessionRevoked]; a provider that does not answer lets the session
// go on. Sessions of other methods pass.
func (i *Instance) CheckSession(ctx context.Context, user types.IDV7, workspace types.NullIDV7, method string) error {
	if !isConnection(method) {
		return nil
	}
	if !workspace.Valid {
		return ErrSessionRevoked
	}
	allowed, err := i.connections.MethodAllowed(ctx, workspace.IDV7, method)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrSessionRevoked
	}
	row, err := i.db.Read().GetRepository().SelectAuthIdentityByUserProvider(ctx,
		&repository.SelectAuthIdentityByUserProviderParams{User: user, Provider: method})
	if db.IsErrNotFound(err) {
		return ErrSessionRevoked
	}
	if err != nil {
		return db.Error(err)
	}
	if isLDAP(method) {
		return i.checkLDAPSession(ctx, method, row)
	}
	if !row.RefreshToken.Valid || row.RefreshToken.String == "" {
		return nil
	}
	return i.refresh(ctx, method, row)
}

// refresh uses an identity's refresh token, keeping the new one the
// provider may give.
func (i *Instance) refresh(ctx context.Context, method string, row *repository.AuthIdentity) error {
	plain, err := sealed.Open(i.key, row.RefreshToken.String)
	if err != nil {
		return fmt.Errorf("failed to decrypt a refresh token: %w", err)
	}
	cfg, err := i.oauthConfig(ctx, method)
	if err != nil {
		i.logger.Warn("failed to check a session at its identity provider", zap.Error(err))
		return nil
	}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, &http.Client{Timeout: providerTimeout})
	token, err := cfg.TokenSource(ctx, &oauth2.Token{RefreshToken: string(plain)}).Token()
	if retrieveErr, ok := errors.AsType[*oauth2.RetrieveError](err); ok && retrieveErr.ErrorCode == "invalid_grant" {
		return ErrSessionRevoked
	}
	if err != nil {
		i.logger.Warn("failed to check a session at its identity provider", zap.Error(err))
		return nil
	}
	if token.RefreshToken == "" || token.RefreshToken == string(plain) {
		return nil
	}
	newToken, err := i.sealToken(token.RefreshToken)
	if err != nil {
		return err
	}
	if err = i.db.Write().GetRepository().SetAuthIdentityRefreshToken(ctx,
		&repository.SetAuthIdentityRefreshTokenParams{ID: row.ID, RefreshToken: db.NullString(newToken)}); err != nil {
		return db.Error(err)
	}
	return nil
}

// providerTimeout bounds a request to a provider.
const providerTimeout = 15 * time.Second

// isConnection tells whether a provider is a connection's method.
func isConnection(provider string) bool {
	_, _, ok := connections.ParseMethod(provider)
	return ok
}

// connection returns the connection of a method.
func (i *Instance) connection(ctx context.Context, method string) (connections.Connection, error) {
	_, id, ok := connections.ParseMethod(method)
	if !ok {
		return connections.Connection{}, connections.ErrNoSuchConnection
	}
	return i.connections.GetByID(ctx, id)
}

// connectionConfig is the OAuth client of a connection, from its issuer's
// discovery document. It asks for a refresh token, to check the sessions
// again later.
func (i *Instance) connectionConfig(ctx context.Context, method string) (*oauth2.Config, error) {
	c, err := i.connection(ctx, method)
	if err != nil {
		return nil, err
	}
	if c.OIDC == nil {
		return nil, fmt.Errorf("%w: not an OpenID Connect connection", errProvider)
	}
	p, err := i.providers.get(ctx, c.OIDC.Issuer)
	if err != nil {
		return nil, err
	}
	scopes := []string{oidc.ScopeOpenID, claimEmail, "profile"}
	if !googleIssuer(c.OIDC.Issuer) {
		// Google gives a refresh token with access_type=offline instead.
		scopes = append(scopes, oidc.ScopeOfflineAccess)
	}
	return &oauth2.Config{
		ClientID:     c.OIDC.ClientID,
		ClientSecret: c.OIDC.ClientSecret,
		Endpoint:     p.Endpoint(),
		RedirectURL:  i.CallbackURL(method),
		Scopes:       scopes,
	}, nil
}

// connectionIdentity checks the ID token of a connection: its signature,
// issuer, audience, expiry and nonce. The email is read from the
// connection's email claim; amr tells whether a second factor was checked.
func (i *Instance) connectionIdentity(
	ctx context.Context,
	method string,
	token *oauth2.Token,
	nonce string,
) (Identity, error) {
	c, err := i.connection(ctx, method)
	if err != nil {
		return Identity{}, err
	}
	if c.OIDC == nil {
		return Identity{}, fmt.Errorf("%w: not an OpenID Connect connection", errProvider)
	}
	p, err := i.providers.get(ctx, c.OIDC.Issuer)
	if err != nil {
		return Identity{}, err
	}
	raw, ok := token.Extra("id_token").(string)
	if !ok || raw == "" {
		return Identity{}, fmt.Errorf("%w: no ID token", errProvider)
	}
	idToken, err := p.Verifier(&oidc.Config{ClientID: c.OIDC.ClientID}).Verify(ctx, raw)
	if err != nil {
		return Identity{}, fmt.Errorf("%w: ID token: %w", errProvider, err)
	}
	if idToken.Nonce != nonce {
		return Identity{}, fmt.Errorf("%w: nonce mismatch", errProvider)
	}
	var all map[string]any
	if err = idToken.Claims(&all); err != nil {
		return Identity{}, fmt.Errorf("%w: ID token claims: %w", errProvider, err)
	}
	if idToken.Subject == "" {
		return Identity{}, fmt.Errorf("%w: no subject", errProvider)
	}
	claim := c.OIDC.EmailClaim
	if claim == "" {
		claim = connections.DefaultEmailClaim
	}
	email, _ := all[claim].(string)
	refreshToken, err := i.sealToken(token.RefreshToken)
	if err != nil {
		return Identity{}, err
	}
	return Identity{
		Provider:     method,
		Subject:      idToken.Subject,
		Email:        strings.ToLower(strings.TrimSpace(email)),
		MFA:          mfaAMR(all["amr"]),
		RefreshToken: refreshToken,
	}, nil
}

// mfaAMR tells whether the amr claim (authentication methods) says a
// second factor was checked (RFC 8176).
func mfaAMR(v any) bool {
	list, ok := v.([]any)
	if !ok {
		return false
	}
	for _, m := range list {
		switch m {
		case "mfa", "otp", "hwk", "sms", "swk":
			return true
		}
	}
	return false
}

// googleIssuer tells whether an issuer is Google's.
func googleIssuer(issuer string) bool {
	return issuer == "https://accounts.google.com"
}

// covered tells whether a workspace's connections can sign in an email:
// it is on a domain the workspace verified.
func (i *Instance) covered(ctx context.Context, workspace types.IDV7, email string) (bool, error) {
	ok, err := i.domains.Covers(ctx, workspace, email)
	if err != nil {
		return false, fmt.Errorf("failed to check the verified domains: %w", err)
	}
	return ok, nil
}

// checkCovered refuses a connection's sign-in of an account whose email is
// not on a domain the workspace verified. Providers pass.
func (i *Instance) checkCovered(ctx context.Context, workspace types.IDV7, provider, email string) error {
	if !isConnection(provider) {
		return nil
	}
	ok, err := i.covered(ctx, workspace, email)
	if err != nil {
		return err
	}
	if !ok {
		return &FlowError{Code: ErrorDomainNotVerified}
	}
	return nil
}

// sealToken encrypts a refresh token; empty stays empty.
func (i *Instance) sealToken(token string) (string, error) {
	if token == "" {
		return "", nil
	}
	s, err := sealed.Seal(i.key, []byte(token))
	if err != nil {
		return "", fmt.Errorf("failed to encrypt a refresh token: %w", err)
	}
	return s, nil
}

// connectionID is the connection of a method, null for a provider.
func connectionID(method string) types.NullIDV7 {
	_, id, ok := connections.ParseMethod(method)
	if !ok {
		return types.NullIDV7{}
	}
	return types.NewNullIDV7FromIDV7(&id)
}

// routeBase is where the routes of a provider or a connection live.
func (i *Instance) routeBase(provider string) string {
	if kind, id, ok := connections.ParseMethod(provider); ok {
		if kind == connections.KindSAML {
			return i.publicURL + SAMLPath + "/" + id.String()
		}
		return i.publicURL + SSOPath + "/" + id.String()
	}
	return i.publicURL + Path + "/" + provider
}

// providerCache keeps the connections' discovered providers an hour.
type providerCache struct {
	mtx sync.Mutex
	m   map[string]cachedProvider
}

type cachedProvider struct {
	p       *oidc.Provider
	fetched time.Time
}

func newProviderCache() *providerCache {
	return &providerCache{m: map[string]cachedProvider{}}
}

// get returns the provider of an issuer, discovered at most an hour ago.
func (c *providerCache) get(ctx context.Context, issuer string) (*oidc.Provider, error) {
	c.mtx.Lock()
	cached, ok := c.m[issuer]
	c.mtx.Unlock()
	if ok && time.Since(cached.fetched) < time.Hour {
		return cached.p, nil
	}
	ctx = oidc.ClientContext(ctx, &http.Client{Timeout: providerTimeout})
	p, err := oidc.NewProvider(ctx, issuer)
	if err != nil {
		return nil, fmt.Errorf("%w: discovery of %s: %w", errProvider, issuer, err)
	}
	c.mtx.Lock()
	c.m[issuer] = cachedProvider{p: p, fetched: time.Now()}
	c.mtx.Unlock()
	return p, nil
}
