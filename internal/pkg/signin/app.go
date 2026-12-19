package signin

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net"
	"net/url"
	"regexp"
	"strconv"

	"busypeople.tech/server/pkg/types"
)

const (
	// IntentApp opens a session of a desktop or mobile app, for the user signed
	// in to the browser that asked for the code ([Instance.AppCode]).
	IntentApp = "app"
	// AppScheme is the app's redirect URL on its own scheme.
	AppScheme = "busypeople://auth/callback"
	// appLoopbackPath is the path of the app's loopback
	// redirect, where its own scheme is not registered.
	appLoopbackPath = "/callback"
)

// ErrBadRedirect is an app redirect URL that is neither the app's
// scheme nor a loopback address, or a malformed PKCE challenge.
var ErrBadRedirect = errors.New("not a redirect of the app")

// pkceChallenge is a S256 challenge: the base64url of a SHA-256, unpadded.
var pkceChallenge = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// pkceVerifier is a PKCE code verifier (RFC 7636, section 4.1).
var pkceVerifier = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)

// AppParams is a signed-in browser handing a session to a desktop or
// mobile app: what its own session carries, and the app's PKCE challenge.
type AppParams struct {
	User      types.IDV7
	Workspace types.IDV7
	// Method is how the browser's session signed in: the app session
	// keeps it, so a workspace's identity provider is checked again at its
	// refreshes.
	Method string
	// MFA tells that the browser's session passed a second factor.
	MFA bool
	// Challenge is the S256 PKCE challenge of the app's verifier.
	Challenge string
	// Redirect is where the browser hands the code to the app
	// ([CheckAppRedirect]).
	Redirect string
}

// AppCode returns a one-time code, valid [CodeTTL], that the app
// trades with its PKCE verifier for its own session
// ([Instance.TradeApp]): [ErrBadRedirect] for a redirect that is not
// the app's, or a challenge that is not S256.
func (i *Instance) AppCode(ctx context.Context, p AppParams) (string, error) {
	if !pkceChallenge.MatchString(p.Challenge) || CheckAppRedirect(p.Redirect) != nil {
		return "", ErrBadRedirect
	}
	return i.keepGrant(ctx, grant{
		Intent:    IntentApp,
		User:      p.User,
		Workspace: p.Workspace,
		Provider:  p.Method,
		MFA:       p.MFA,
		Challenge: p.Challenge,
	})
}

// TradeApp trades a code of [Instance.AppCode] and the app's PKCE
// verifier for the sign-in it stands for. A code works once, in its
// workspace only, for [CodeTTL]; a wrong verifier uses it up too
// ([ErrInvalidCode]).
func (i *Instance) TradeApp(
	ctx context.Context,
	code, verifier string,
	workspace types.NullIDV7,
) (SignedIn, error) {
	g, err := i.takeGrant(ctx, code)
	if err != nil {
		return SignedIn{}, err
	}
	if g.Intent != IntentApp || !workspace.Valid || workspace.IDV7 != g.Workspace ||
		!verifies(verifier, g.Challenge) {
		return SignedIn{}, ErrInvalidCode
	}
	// Deactivated since the browser asked for the code: no session.
	usr, err := i.users.Get(ctx, g.User)
	if err != nil || !usr.Active() {
		return SignedIn{}, ErrInvalidCode
	}
	return SignedIn{User: usr, Workspace: g.Workspace, Provider: g.Provider, MFA: g.MFA}, nil
}

// CheckAppRedirect tells whether a URL is one the app listens
// at: its scheme ([AppScheme]), or its loopback server
// (http://127.0.0.1:<port>/callback or http://[::1]:<port>/callback, RFC
// 8252), with nothing else.
func CheckAppRedirect(redirect string) error {
	if redirect == AppScheme {
		return nil
	}
	u, err := url.Parse(redirect)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		u.Path != appLoopbackPath || u.Opaque != "" {
		return ErrBadRedirect
	}
	ip := net.ParseIP(u.Hostname())
	if ip == nil || !ip.IsLoopback() {
		// Not "localhost": a name can resolve elsewhere (RFC 8252, 8.3).
		return ErrBadRedirect
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1024 || port > 65535 {
		return ErrBadRedirect
	}
	return nil
}

// verifies tells whether a PKCE verifier matches a S256 challenge.
func verifies(verifier, challenge string) bool {
	if !pkceVerifier.MatchString(verifier) {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	want := base64.RawURLEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(want), []byte(challenge)) == 1
}
