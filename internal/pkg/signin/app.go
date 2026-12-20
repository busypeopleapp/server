package signin

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"busypeople.tech/server/pkg/types"
)

const (
	// IntentApp opens a session of a desktop, mobile or command line app,
	// for the user signed in to the browser that asked for the code
	// ([Instance.AppCode]).
	IntentApp = "app"
	// IntentAppReauth confirms it is the user in a desktop, mobile or
	// command line app, with the confirmation of the browser that asked for
	// the code ([Instance.AppCode], [Instance.TradeAppReauth]): for an app
	// whose user can only confirm with a method the browser has (a security
	// key, a passkey, a provider).
	IntentAppReauth = "app_reauth"
	// AppScheme is the app's redirect URL on its own scheme.
	AppScheme = "busypeople://auth/callback"
	// AppOOB is the redirect of an app that cannot take the code itself,
	// such as a command line app over SSH (OAuth's out-of-band
	// convention): the browser shows the code, which the user types in the
	// app. Its codes are short ([OOBCodeLength]) and live [OOBCodeTTL].
	AppOOB = "urn:ietf:wg:oauth:2.0:oob"
	// OOBCodeLength is the length of an out-of-band code, in Crockford's
	// base32 (60 bits): the app's PKCE verifier, not the code, keeps it
	// useless to anyone else.
	OOBCodeLength = 12
	// OOBCodeTTL is how long an out-of-band code lives: long enough to type
	// it through a remote terminal.
	OOBCodeTTL = 10 * time.Minute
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

// crockford is Crockford's base32 alphabet: no I, L, O nor U, which read
// like other characters.
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// AppParams is a signed-in browser handing a session, or a confirmation
// that it is the user, to a desktop or mobile app: what its own session
// carries, and the app's PKCE challenge.
type AppParams struct {
	// Intent is [IntentApp] (the default, when empty) or [IntentAppReauth].
	Intent string
	User   types.IDV7
	// Workspace is the browser session's; none for an instance admin on the
	// admin host, whose app session is then outside any workspace.
	Workspace types.NullIDV7
	// Method is how the browser's session signed in: the app session
	// keeps it, so a workspace's identity provider is checked again at its
	// refreshes.
	Method string
	// MFA tells that the browser's session passed a second factor.
	MFA bool
	// AuthenticatedAt is when the browser's session last proved who the
	// user is: the app's session keeps it, and counts as a recent sign-in
	// no longer than the browser's does.
	AuthenticatedAt time.Time
	// Challenge is the S256 PKCE challenge of the app's verifier.
	Challenge string
	// Redirect is where the browser hands the code to the app
	// ([CheckAppRedirect]), or [AppOOB].
	Redirect string
}

// AppGrant is a one-time code for an app, and when it expires.
type AppGrant struct {
	Code    string
	Expires time.Time
}

// AppCode returns a one-time code that the app trades with its PKCE
// verifier for its own session ([Instance.TradeApp]), or for a
// confirmation that it is the user ([Instance.TradeAppReauth], with
// [IntentAppReauth]), valid [CodeTTL], or [OOBCodeTTL] for a short code
// to type ([AppOOB]): [ErrBadRedirect] for a redirect that is not the
// app's, or a challenge that is not S256.
func (i *Instance) AppCode(ctx context.Context, p AppParams) (AppGrant, error) {
	if !pkceChallenge.MatchString(p.Challenge) || CheckAppRedirect(p.Redirect) != nil {
		return AppGrant{}, ErrBadRedirect
	}
	intent := p.Intent
	if intent == "" {
		intent = IntentApp
	}
	if intent != IntentApp && intent != IntentAppReauth {
		return AppGrant{}, fmt.Errorf("unknown app intent %q", intent)
	}
	g := grant{
		Intent:          intent,
		User:            p.User,
		Workspace:       p.Workspace.IDV7,
		Provider:        p.Method,
		MFA:             p.MFA,
		AuthenticatedAt: p.AuthenticatedAt,
		Challenge:       p.Challenge,
	}
	newCode, ttl := randomToken, CodeTTL
	if p.Redirect == AppOOB {
		newCode, ttl = oobCode, OOBCodeTTL
	}
	code, err := newCode()
	if err != nil {
		return AppGrant{}, err
	}
	if err = i.keepGrantAs(ctx, code, g, ttl); err != nil {
		return AppGrant{}, err
	}
	return AppGrant{Code: code, Expires: time.Now().Add(ttl)}, nil
}

// TradeApp trades a code of [Instance.AppCode] and the app's PKCE
// verifier for the sign-in it stands for, with the time the browser last
// proved who the user is. A code works once, in its workspace only
// (outside any for a code given outside one, to an instance admin
// still), until it expires; a wrong verifier, or a code of
// [IntentAppReauth], uses it up too ([ErrInvalidCode]). An out-of-band
// code is read whatever its case, spaces and dashes.
func (i *Instance) TradeApp(
	ctx context.Context,
	code, verifier string,
	workspace types.NullIDV7,
) (SignedIn, error) {
	g, err := i.takeAppGrant(ctx, IntentApp, code, verifier, workspace)
	if err != nil {
		return SignedIn{}, err
	}
	// Deactivated since the browser asked for the code, or no longer an
	// instance admin for a session outside any workspace: no session.
	usr, err := i.users.Get(ctx, g.User)
	if err != nil || !usr.Active() || g.Workspace.Zero() && !usr.InstanceAdmin() {
		return SignedIn{}, ErrInvalidCode
	}
	return SignedIn{
		User: usr, Workspace: g.Workspace, Provider: g.Provider, MFA: g.MFA, AuthenticatedAt: g.AuthenticatedAt,
	}, nil
}

// TradeAppReauth trades a code of [Instance.AppCode] with
// [IntentAppReauth] and the app's PKCE verifier for the time the browser
// last proved who the user is, for the app session of user in workspace
// (none outside any) to count as a recent sign-in from then. A code works
// once, for its user and workspace only, until it expires; a wrong
// verifier, or a code of [IntentApp], uses it up too ([ErrInvalidCode]).
func (i *Instance) TradeAppReauth(
	ctx context.Context,
	code, verifier string,
	user types.IDV7,
	workspace types.NullIDV7,
) (time.Time, error) {
	g, err := i.takeAppGrant(ctx, IntentAppReauth, code, verifier, workspace)
	if err != nil {
		return time.Time{}, err
	}
	if g.User != user {
		return time.Time{}, ErrInvalidCode
	}
	return g.AuthenticatedAt, nil
}

// CheckAppRedirect tells whether a URL is one the app listens
// at: its scheme ([AppScheme]), or its loopback server
// (http://127.0.0.1:<port>/callback or http://[::1]:<port>/callback, RFC
// 8252), with nothing else; or [AppOOB], for an app that listens nowhere.
func CheckAppRedirect(redirect string) error {
	if redirect == AppScheme || redirect == AppOOB {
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

// takeAppGrant reads what an app's code stands for, once: [ErrInvalidCode]
// for a code of another intent, another workspace (or one outside any for
// a code given in one, and the other way round), a verifier that does not
// match its challenge, or a code made before codes kept the time the
// browser proved who the user is.
func (i *Instance) takeAppGrant(
	ctx context.Context,
	intent, code, verifier string,
	workspace types.NullIDV7,
) (grant, error) {
	g, err := i.takeGrant(ctx, normalizeOOBCode(code))
	if err != nil {
		return grant{}, err
	}
	inWorkspace := !g.Workspace.Zero()
	if g.Intent != intent || workspace.Valid != inWorkspace || inWorkspace && workspace.IDV7 != g.Workspace ||
		g.AuthenticatedAt.IsZero() || !verifies(verifier, g.Challenge) {
		return grant{}, ErrInvalidCode
	}
	return g, nil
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

// oobCode is a random out-of-band code: [OOBCodeLength] characters of
// Crockford's base32.
func oobCode() (string, error) {
	b := make([]byte, OOBCodeLength)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("failed to generate a code: %w", err)
	}
	for n, v := range b {
		// 256 is a multiple of 32: every character is as likely.
		b[n] = crockford[int(v)%len(crockford)]
	}
	return string(b), nil
}

// normalizeOOBCode reads a typed out-of-band code: its case, spaces and
// dashes do not matter, and O, I and L read as 0, 1 and 1, as Crockford's
// base32 does. Any other code is returned as it is.
func normalizeOOBCode(code string) string {
	typed := strings.Map(func(r rune) rune {
		switch r {
		case ' ', '-':
			return -1
		case 'o', 'O':
			return '0'
		case 'i', 'I', 'l', 'L':
			return '1'
		}
		if r >= 'a' && r <= 'z' {
			return r - 'a' + 'A'
		}
		return r
	}, code)
	if len(typed) != OOBCodeLength {
		return code
	}
	for _, r := range typed {
		if !strings.ContainsRune(crockford, r) {
			return code
		}
	}
	return typed
}
