package signin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/oauth2"
)

// claimEmail is the email's scope, claim and usual SAML attribute.
const claimEmail = "email"

// errProvider is a provider's answer that does not sign anyone in.
var errProvider = errors.New("the provider's answer is not valid")

// keySets are the providers' signing keys, fetched once and refreshed by
// go-oidc when a token names an unknown key.
type keySets struct {
	mtx  sync.Mutex
	sets map[string]*oidc.RemoteKeySet
}

func newKeySets() *keySets {
	return &keySets{sets: map[string]*oidc.RemoteKeySet{}}
}

func (k *keySets) get(jwksURL string) *oidc.RemoteKeySet {
	k.mtx.Lock()
	defer k.mtx.Unlock()
	set, ok := k.sets[jwksURL]
	if !ok {
		// The key set outlives the request that first needs it.
		set = oidc.NewRemoteKeySet(context.Background(), jwksURL) //nolint:contextcheck // long-lived cache
		k.sets[jwksURL] = set
	}
	return set
}

// oidcEndpoint is the OpenID Connect provider p, nil for GitHub.
func (i *Instance) oidcEndpoint(provider string) *OIDCEndpoint {
	switch provider {
	case ProviderGoogle:
		return &i.endpoints.Google
	case ProviderApple:
		return &i.endpoints.Apple
	case ProviderMicrosoft:
		return &i.endpoints.Microsoft
	case ProviderLinkedIn:
		return &i.endpoints.LinkedIn
	}
	return nil
}

// usesPKCE tells whether a provider takes PKCE. Apple and LinkedIn do not
// document it for web apps; their flows keep state, nonce and the client
// secret.
func usesPKCE(provider string) bool {
	return provider != ProviderApple && provider != ProviderLinkedIn
}

// oauthConfig is the OAuth client of the instance at a provider.
func (i *Instance) oauthConfig(ctx context.Context, provider string) (*oauth2.Config, error) {
	if isConnection(provider) {
		return i.connectionConfig(ctx, provider)
	}
	clientID, err := i.settings.GetString(ctx, SettingsCategory, providerKey(provider, keyClientID))
	if err != nil {
		return nil, fmt.Errorf("failed to read the %s client ID: %w", provider, err)
	}
	cfg := &oauth2.Config{ClientID: clientID, RedirectURL: i.CallbackURL(provider)}
	if provider == ProviderApple {
		if cfg.ClientSecret, err = i.appleSecret(ctx, clientID); err != nil {
			return nil, err
		}
	} else if cfg.ClientSecret, err = i.settings.GetString(ctx, SettingsCategory,
		providerKey(provider, keyClientSecret)); err != nil {
		return nil, fmt.Errorf("failed to read the %s client secret: %w", provider, err)
	}
	if e := i.oidcEndpoint(provider); e != nil {
		cfg.Endpoint = oauth2.Endpoint{AuthURL: e.AuthURL, TokenURL: e.TokenURL, AuthStyle: oauth2.AuthStyleInParams}
		cfg.Scopes = []string{oidc.ScopeOpenID, claimEmail}
		if provider != ProviderApple {
			cfg.Scopes = append(cfg.Scopes, "profile")
		}
		return cfg, nil
	}
	cfg.Endpoint = oauth2.Endpoint{
		AuthURL:   i.endpoints.GitHub.AuthURL,
		TokenURL:  i.endpoints.GitHub.TokenURL,
		AuthStyle: oauth2.AuthStyleInParams,
	}
	cfg.Scopes = []string{"read:user", "user:email"}
	return cfg, nil
}

// authURL is where the browser goes to sign in at a provider.
func (i *Instance) authURL(cfg *oauth2.Config, provider, state, nonce, verifier string) string {
	opts := []oauth2.AuthCodeOption{}
	if i.oidcEndpoint(provider) != nil || isConnection(provider) {
		opts = append(opts, oidc.Nonce(nonce))
	}
	if isConnection(provider) {
		// Google's way to ask for a refresh token; others ignore it.
		opts = append(opts, oauth2.AccessTypeOffline)
	}
	if usesPKCE(provider) {
		opts = append(opts, oauth2.S256ChallengeOption(verifier))
	}
	switch provider {
	case ProviderApple:
		// Apple posts the answer back when the email is asked for.
		opts = append(opts, oauth2.SetAuthURLParam("response_mode", "form_post"))
	case ProviderGoogle, ProviderMicrosoft:
		opts = append(opts, oauth2.SetAuthURLParam("prompt", "select_account"))
	}
	return cfg.AuthCodeURL(state, opts...)
}

// identity trades a provider's code for who signed in.
func (i *Instance) identity(ctx context.Context, provider, code, nonce, verifier string) (Identity, error) {
	cfg, err := i.oauthConfig(ctx, provider)
	if err != nil {
		return Identity{}, err
	}
	opts := []oauth2.AuthCodeOption{}
	if usesPKCE(provider) {
		opts = append(opts, oauth2.VerifierOption(verifier))
	}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, &http.Client{Timeout: providerTimeout})
	token, err := cfg.Exchange(ctx, code, opts...)
	if err != nil {
		return Identity{}, fmt.Errorf("%w: code exchange: %w", errProvider, err)
	}
	if isConnection(provider) {
		return i.connectionIdentity(ctx, provider, token, nonce)
	}
	if e := i.oidcEndpoint(provider); e != nil {
		return i.oidcIdentity(ctx, provider, *e, cfg.ClientID, token, nonce)
	}
	return i.githubIdentity(ctx, cfg.Client(ctx, token))
}

// oidcIdentity checks the ID token of an OpenID Connect provider: its
// signature, issuer, audience, expiry and nonce.
func (i *Instance) oidcIdentity(
	ctx context.Context,
	provider string,
	e OIDCEndpoint,
	clientID string,
	token *oauth2.Token,
	nonce string,
) (Identity, error) {
	raw, ok := token.Extra("id_token").(string)
	if !ok || raw == "" {
		return Identity{}, fmt.Errorf("%w: no ID token", errProvider)
	}
	multiTenant := strings.Contains(e.Issuer, "{tenantid}")
	verifier := oidc.NewVerifier(e.Issuer, i.keys.get(e.JWKSURL), &oidc.Config{
		ClientID:        clientID,
		SkipIssuerCheck: multiTenant,
	})
	idToken, err := verifier.Verify(ctx, raw)
	if err != nil {
		return Identity{}, fmt.Errorf("%w: ID token: %w", errProvider, err)
	}
	var c claims
	if err = idToken.Claims(&c); err != nil {
		return Identity{}, fmt.Errorf("%w: ID token claims: %w", errProvider, err)
	}
	// LinkedIn leaves the nonce out of its ID tokens: the state and the
	// code traded by this server with its secret bind the answer instead.
	if c.Nonce != nonce && (provider != ProviderLinkedIn || c.Nonce != "") {
		return Identity{}, fmt.Errorf("%w: nonce mismatch", errProvider)
	}
	// The common endpoint signs for every tenant: the issuer must be the
	// one of the token's own tenant.
	if multiTenant && (c.TenantID == "" || c.Issuer != strings.ReplaceAll(e.Issuer, "{tenantid}", c.TenantID)) {
		return Identity{}, fmt.Errorf("%w: issuer %q is not the one of its tenant", errProvider, c.Issuer)
	}
	if c.Subject == "" {
		return Identity{}, fmt.Errorf("%w: no subject", errProvider)
	}
	return c.identity(provider), nil
}

// githubIdentity reads the GitHub account signing in, and its primary
// email, trusted when GitHub verified it.
func (i *Instance) githubIdentity(ctx context.Context, client *http.Client) (Identity, error) {
	var user struct {
		ID int64 `json:"id"`
	}
	if err := i.githubGet(ctx, client, "/user", &user); err != nil {
		return Identity{}, err
	}
	if user.ID == 0 {
		return Identity{}, fmt.Errorf("%w: no GitHub user id", errProvider)
	}
	var emails []struct {
		Email    string `json:"email"`
		Primary  bool   `json:"primary"`
		Verified bool   `json:"verified"`
	}
	if err := i.githubGet(ctx, client, "/user/emails", &emails); err != nil {
		return Identity{}, err
	}
	id := Identity{Provider: ProviderGitHub, Subject: strconv.FormatInt(user.ID, 10)}
	for _, e := range emails {
		if e.Primary {
			id.Email = strings.ToLower(strings.TrimSpace(e.Email))
			id.EmailTrusted = e.Verified && id.Email != ""
		}
	}
	return id, nil
}

func (i *Instance) githubGet(ctx context.Context, client *http.Client, path string, dest any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, i.endpoints.GitHub.APIURL+path, http.NoBody)
	if err != nil {
		return fmt.Errorf("failed to build the GitHub request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: GitHub %s: %w", errProvider, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: GitHub %s: status %d", errProvider, path, resp.StatusCode)
	}
	if err = json.NewDecoder(resp.Body).Decode(dest); err != nil {
		return fmt.Errorf("%w: GitHub %s: %w", errProvider, path, err)
	}
	return nil
}

// appleSecret is the client secret Apple takes: a JWT the instance signs
// with its Sign in with Apple key, valid five minutes.
func (i *Instance) appleSecret(ctx context.Context, clientID string) (string, error) {
	values := map[string]string{}
	for _, key := range []string{keyTeamID, keyKeyID, keyPrivateKey} {
		v, err := i.settings.GetString(ctx, SettingsCategory, providerKey(ProviderApple, key))
		if err != nil {
			return "", fmt.Errorf("failed to read the Apple %s: %w", key, err)
		}
		values[key] = v
	}
	key, err := jwt.ParseECPrivateKeyFromPEM([]byte(values[keyPrivateKey]))
	if err != nil {
		return "", fmt.Errorf("the Apple private key is not a valid PEM EC key: %w", err)
	}
	now := time.Now()
	token := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.RegisteredClaims{
		Issuer:    values[keyTeamID],
		Subject:   clientID,
		Audience:  jwt.ClaimStrings{i.endpoints.Apple.Issuer},
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(5 * time.Minute)),
	})
	token.Header["kid"] = values[keyKeyID]
	secret, err := token.SignedString(key)
	if err != nil {
		return "", fmt.Errorf("failed to sign the Apple client secret: %w", err)
	}
	return secret, nil
}
