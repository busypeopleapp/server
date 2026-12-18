package testhelpers

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"maps"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

// FakeIDP is a fake sign-in provider for tests: an OpenID Connect provider
// (with its discovery document) whose token endpoint answers an ID token
// signed with its key, with the claims a test sets, and GitHub's user API.
type FakeIDP struct {
	Server *httptest.Server
	// Issuer is the iss of its ID tokens, the server's URL by default.
	Issuer string

	mtx       sync.Mutex
	key       *rsa.PrivateKey
	claims    map[string]any
	tokenForm url.Values
	ghUser    any
	ghEmails  any
	refresh   string
	invalid   bool
}

// NewFakeIDP starts a fake provider, stopped with the test.
func NewFakeIDP(t testing.TB) *FakeIDP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	idp := &FakeIDP{key: key}
	mux := http.NewServeMux()
	mux.HandleFunc("/token", idp.serveToken)
	mux.HandleFunc("/.well-known/openid-configuration", idp.serveDiscovery)
	mux.HandleFunc("/jwks", idp.serveJWKS)
	mux.HandleFunc(
		"/user",
		func(w http.ResponseWriter, _ *http.Request) { idp.serveJSON(w, func() any { return idp.ghUser }) },
	)
	mux.HandleFunc("/user/emails", func(w http.ResponseWriter, _ *http.Request) {
		idp.serveJSON(w, func() any { return idp.ghEmails })
	})
	idp.Server = httptest.NewServer(mux)
	idp.Issuer = idp.Server.URL
	t.Cleanup(idp.Server.Close)
	return idp
}

// SetClaims sets the claims of the next ID tokens; iss, aud, iat and exp
// are added when missing.
func (f *FakeIDP) SetClaims(claims map[string]any) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.claims = claims
}

// SetGitHub sets the answers of GitHub's /user and /user/emails.
func (f *FakeIDP) SetGitHub(user, emails any) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.ghUser, f.ghEmails = user, emails
}

// SetRefreshToken sets the refresh token the token endpoint gives, and
// whether it refuses refresh tokens (invalid_grant).
func (f *FakeIDP) SetRefreshToken(token string, invalidGrant bool) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.refresh, f.invalid = token, invalidGrant
}

// TokenForm is the form of the last token request.
func (f *FakeIDP) TokenForm() url.Values {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return f.tokenForm
}

func (f *FakeIDP) serveToken(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	f.mtx.Lock()
	f.tokenForm = r.PostForm
	refresh, invalid := f.refresh, f.invalid
	if invalid && r.PostForm.Get("grant_type") == "refresh_token" {
		f.mtx.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant"})
		return
	}
	clientID := r.PostForm.Get("client_id")
	if user, _, ok := r.BasicAuth(); ok {
		clientID = user
	}
	claims := jwt.MapClaims{"iss": f.Issuer, "aud": clientID, "iat": time.Now().Unix(),
		"exp": time.Now().Add(time.Hour).Unix()}
	maps.Copy(claims, f.claims)
	f.mtx.Unlock()
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = "k1"
	idToken, err := token.SignedString(f.key)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	answer := map[string]any{"access_token": "access", "token_type": "Bearer", "expires_in": 3600, "id_token": idToken}
	if refresh != "" {
		answer["refresh_token"] = refresh
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(answer)
}

func (f *FakeIDP) serveDiscovery(w http.ResponseWriter, _ *http.Request) {
	f.mtx.Lock()
	issuer := f.Issuer
	f.mtx.Unlock()
	base := f.Server.URL
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"issuer":                                issuer,
		"authorization_endpoint":                base + "/authorize",
		"token_endpoint":                        base + "/token",
		"jwks_uri":                              base + "/jwks",
		"id_token_signing_alg_values_supported": []string{"RS256"},
	})
}

func (f *FakeIDP) serveJWKS(w http.ResponseWriter, _ *http.Request) {
	pub := f.key.PublicKey
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]any{{
		"kty": "RSA", "kid": "k1", "use": "sig", "alg": "RS256",
		"n": base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
	}}})
}

func (f *FakeIDP) serveJSON(w http.ResponseWriter, value func() any) {
	f.mtx.Lock()
	v := value()
	f.mtx.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
