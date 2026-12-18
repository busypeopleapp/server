package signin

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"go.uber.org/zap"
	"golang.org/x/oauth2"

	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// What a sign-in at a provider is for.
const (
	// IntentSignIn opens a session.
	IntentSignIn = "signin"
	// IntentActivate opens a session and activates the invited account of
	// its activation token.
	IntentActivate = "activate"
	// IntentLink links the identity to the signed-in user (from a ticket).
	IntentLink = "link"
	// IntentReauth confirms it is the signed-in user (from a ticket).
	IntentReauth = "reauth"
)

const (
	// FlowTTL is how long a sign-in at a provider may take.
	FlowTTL = 10 * time.Minute
	// CodeTTL is how long the web app has to trade a sign-in's code.
	CodeTTL = 2 * time.Minute
	// CookieName binds a sign-in to the browser that started it.
	CookieName = "busypeople_signin"
	// webCallback is the web app's page that takes a sign-in's code.
	webCallback = "/auth/callback"
	// maxReturn is the longest return path kept.
	maxReturn = 512
)

// StartParams starts a sign-in at a provider.
type StartParams struct {
	Provider string
	// Workspace is the identifier of the workspace signing in; a ticket
	// names it instead.
	Workspace string
	// Return is a path of the web app to go back to; anything else is
	// dropped.
	Return string
	// Intent is IntentSignIn (the default) or IntentActivate, with the
	// invitation's Activation token.
	Intent     string
	Activation string
	// Ticket is one of [Instance.Ticket], for a signed-in user.
	Ticket string
}

// Started is a sign-in under way: the browser goes to URL, with a cookie
// of Cookie until Expires.
type Started struct {
	URL     string
	Cookie  string
	Expires time.Time
}

// CallbackParams is the provider's answer, and the browser's cookie. A
// SAML identity provider answers SAMLResponse, with the state as its relay
// state.
type CallbackParams struct {
	State        string
	Code         string
	SAMLResponse string
	Error        string
	Cookie       string
}

// flow is a sign-in under way, kept in the cache.
type flow struct {
	Provider   string         `json:"provider"`
	Workspace  types.IDV7     `json:"workspace"`
	Verifier   string         `json:"verifier"`
	Nonce      string         `json:"nonce"`
	RequestID  string         `json:"request_id,omitempty"`
	Return     string         `json:"return,omitempty"`
	Intent     string         `json:"intent"`
	Activation string         `json:"activation,omitempty"`
	User       types.NullIDV7 `json:"user"`
	Binding    string         `json:"binding"`
}

// ticket starts a sign-in for a signed-in user, from a top-level
// navigation that carries no bearer token.
type ticket struct {
	User      types.IDV7 `json:"user"`
	Workspace types.IDV7 `json:"workspace"`
	Provider  string     `json:"provider"`
	Intent    string     `json:"intent"`
	Return    string     `json:"return,omitempty"`
}

// Ticket returns a one-time start URL, valid [CodeTTL], for a signed-in
// user to link an identity of a provider (IntentLink) or confirm it is
// them (IntentReauth), back to the return path.
func (i *Instance) Ticket(
	ctx context.Context,
	user, workspace types.IDV7,
	provider, intent, ret string,
) (string, error) {
	if isLDAP(provider) {
		// A directory is not a redirect away: its identity is linked at
		// its first sign-in, and the password confirms it is the user.
		return "", ErrNotAllowed
	}
	allowed, err := i.Allowed(ctx, workspace, provider)
	if err != nil {
		return "", err
	}
	if !allowed {
		return "", ErrNotAllowed
	}
	token, err := randomToken()
	if err != nil {
		return "", err
	}
	t := ticket{User: user, Workspace: workspace, Provider: provider, Intent: intent, Return: cleanReturn(ret)}
	if err = i.store.Set(ctx, ticketKey(token), t, CodeTTL); err != nil {
		return "", fmt.Errorf("failed to keep the ticket: %w", err)
	}
	return i.routeBase(provider) + "/start?" + url.Values{"ticket": {token}}.Encode(), nil
}

// Start starts a sign-in at a provider. A sign-in that cannot start is a
// [*FlowError], whose Redirect shows it in the workspace when it is known.
func (i *Instance) Start(ctx context.Context, p StartParams) (Started, error) {
	f, err := i.newFlow(ctx, p)
	if err != nil {
		return Started{}, err
	}
	state, err := randomToken()
	if err != nil {
		return Started{}, err
	}
	cookie, err := randomToken()
	if err != nil {
		return Started{}, err
	}
	to, err := i.startAt(ctx, &f, state)
	if err != nil {
		return Started{}, err
	}
	f.Binding = hashToken(cookie)
	if err = i.store.Set(ctx, flowKey(state), f, FlowTTL); err != nil {
		return Started{}, fmt.Errorf("failed to keep the sign-in: %w", err)
	}
	return Started{URL: to, Cookie: cookie, Expires: time.Now().Add(FlowTTL)}, nil
}

// Callback ends a sign-in at a provider, and returns where the browser
// goes: the web app's callback in the workspace, with a one-time code
// (code), or an error (error, one of the Error* codes). A link is done
// there and then. The answer carries provider and intent, and return when
// the sign-in started with one. An error is returned only when the
// workspace is not known (an expired or forged state): there is nowhere
// to send the browser.
func (i *Instance) Callback(ctx context.Context, provider string, p CallbackParams) (string, error) {
	f, err := i.takeFlow(ctx, provider, p)
	if err != nil {
		return "", err
	}
	values := url.Values{"provider": {provider}, "intent": {f.Intent}}
	if f.Return != "" {
		values.Set("return", f.Return)
	}
	code, err := i.finish(ctx, f, p)
	if flowErr, ok := errors.AsType[*FlowError](err); ok {
		values.Set("error", flowErr.Code)
	} else if err != nil {
		i.logger.Warn("failed to finish a sign-in", zap.String("provider", provider), zap.Error(err))
		values.Set("error", ErrorProviderError)
	} else if code != "" {
		values.Set("code", code)
	}
	return i.webCallback(ctx, f.Workspace, values)
}

// newFlow checks a sign-in's start: the provider, the workspace, and what
// the sign-in is for.
func (i *Instance) newFlow(ctx context.Context, p StartParams) (flow, error) {
	f := flow{Provider: p.Provider, Intent: IntentSignIn, Return: cleanReturn(p.Return)}
	if p.Ticket != "" {
		var t ticket
		key := ticketKey(p.Ticket)
		if err := i.store.Get(ctx, key, &t); err != nil || t.Provider != p.Provider {
			return flow{}, &FlowError{Code: ErrorStateExpired, Provider: p.Provider}
		}
		i.store.Delete(ctx, key)
		f.Workspace, f.User, f.Intent, f.Return = t.Workspace, types.NewNullIDV7FromIDV7(&t.User), t.Intent, t.Return
	} else {
		id, err := types.NewIDV7(p.Workspace)
		if err != nil {
			return flow{}, &FlowError{Code: ErrorMethodNotAllowed, Provider: p.Provider}
		}
		f.Workspace = id
		if p.Intent == IntentActivate && p.Activation != "" {
			f.Intent, f.Activation = IntentActivate, p.Activation
		}
	}
	ws, err := i.workspaces.Get(ctx, f.Workspace)
	if errors.Is(err, workspaces.ErrNoSuchWorkspace) || err == nil && ws.DeletedAt() != nil {
		return flow{}, &FlowError{Code: ErrorMethodNotAllowed, Provider: p.Provider}
	}
	if err != nil {
		return flow{}, fmt.Errorf("failed to read the workspace: %w", err)
	}
	allowed, err := i.Allowed(ctx, f.Workspace, p.Provider)
	if err != nil {
		return flow{}, err
	}
	if !allowed {
		return flow{}, i.flowError(ctx, f, ErrorMethodNotAllowed)
	}
	return f, nil
}

// startAt is where the browser goes to sign in at the provider of f,
// keeping in f what checks its answer.
func (i *Instance) startAt(ctx context.Context, f *flow, state string) (string, error) {
	if isSAML(f.Provider) {
		to, requestID, err := i.samlStart(ctx, f.Provider, state)
		f.RequestID = requestID
		return to, err
	}
	cfg, err := i.oauthConfig(ctx, f.Provider)
	if err != nil {
		return "", err
	}
	if f.Nonce, err = randomToken(); err != nil {
		return "", err
	}
	f.Verifier = oauth2.GenerateVerifier()
	return i.authURL(cfg, f.Provider, state, f.Nonce, f.Verifier), nil
}

// takeFlow finds the sign-in a provider's answer is for, once, from the
// browser that started it.
func (i *Instance) takeFlow(ctx context.Context, provider string, p CallbackParams) (flow, error) {
	var f flow
	key := flowKey(p.State)
	if p.State == "" || i.store.Get(ctx, key, &f) != nil || f.Provider != provider {
		return flow{}, &FlowError{Code: ErrorStateExpired, Provider: provider}
	}
	if i.store.Incr(ctx, usedKey(key), FlowTTL) != 1 {
		return flow{}, &FlowError{Code: ErrorStateExpired, Provider: provider}
	}
	i.store.Delete(ctx, key)
	if p.Cookie == "" || hashToken(p.Cookie) != f.Binding {
		return flow{}, i.flowError(ctx, f, ErrorStateExpired)
	}
	return f, nil
}

// finish checks the provider's answer and what the sign-in is for, and
// returns its one-time code (none for a link).
func (i *Instance) finish(ctx context.Context, f flow, p CallbackParams) (string, error) {
	switch {
	case p.Error == ErrorAccessDenied || p.Error == "user_cancelled_authorize" || p.Error == "user_cancelled_login":
		return "", &FlowError{Code: ErrorAccessDenied}
	case p.Error != "" || p.Code == "" && p.SAMLResponse == "":
		return "", &FlowError{Code: ErrorProviderError}
	}
	allowed, err := i.Allowed(ctx, f.Workspace, f.Provider)
	if err != nil {
		return "", err
	}
	if !allowed {
		return "", &FlowError{Code: ErrorMethodNotAllowed}
	}
	var id Identity
	if isSAML(f.Provider) {
		id, err = i.samlIdentity(ctx, f.Provider, p.SAMLResponse, f.RequestID)
	} else {
		id, err = i.identity(ctx, f.Provider, p.Code, f.Nonce, f.Verifier)
	}
	if err != nil {
		return "", err
	}
	switch f.Intent {
	case IntentLink:
		return "", i.link(ctx, f.Workspace, f.User.IDV7, id)
	case IntentReauth:
		return i.reauthCode(ctx, f, id)
	default:
		return i.signInCode(ctx, f, id)
	}
}

// signInCode finds the account of an identity, and returns the code that
// opens its session.
func (i *Instance) signInCode(ctx context.Context, f flow, id Identity) (string, error) {
	g := grant{Intent: f.Intent, Workspace: f.Workspace, Provider: id.Provider, Subject: id.Subject, Email: id.Email,
		MFA: id.MFA, Activation: f.Activation, RefreshToken: id.RefreshToken}
	var err error
	if g.User, g.Link, err = i.accountOf(ctx, f.Workspace, id); err != nil {
		return "", err
	}
	usr, err := i.users.Get(ctx, g.User)
	if err != nil {
		return "", fmt.Errorf("failed to read the account: %w", err)
	}
	if f.Intent == IntentActivate {
		invited, errOTT := i.auth.ParseOneTimeToken(ctx, f.Activation, mails.ActivateOTTUsage, false)
		if errOTT != nil {
			return "", &FlowError{Code: ErrorStateExpired}
		}
		if invited.ID() != usr.ID() {
			return "", &FlowError{Code: ErrorWrongAccount}
		}
	} else if !usr.Active() {
		return "", &FlowError{Code: ErrorAccountNotActivated}
	}
	if err = i.checkCovered(ctx, f.Workspace, id.Provider, usr.Email()); err != nil {
		return "", err
	}
	allowed, err := i.wsSettings.EmailAllowed(ctx, f.Workspace, usr.Email())
	if err != nil {
		return "", fmt.Errorf("failed to check the email domain: %w", err)
	}
	if !allowed {
		return "", &FlowError{Code: ErrorEmailDomainNotAllowed}
	}
	return i.keepGrant(ctx, g)
}

// accountOf finds the account of an identity: the one it is linked to,
// else the one of its email, which the provider must vouch for, and then
// links it (link). A connection vouches for the emails of the domains its
// workspace verified, and only those.
func (i *Instance) accountOf(ctx context.Context, workspace types.IDV7, id Identity) (types.IDV7, bool, error) {
	userID, found, err := i.findIdentity(ctx, id)
	if err != nil || found {
		return userID, false, err
	}
	if isConnection(id.Provider) && id.Email != "" {
		if id.EmailTrusted, err = i.covered(ctx, workspace, id.Email); err != nil {
			return types.IDV7{}, false, err
		}
		if !id.EmailTrusted {
			return types.IDV7{}, false, &FlowError{Code: ErrorDomainNotVerified}
		}
	}
	if !id.EmailTrusted {
		return types.IDV7{}, false, &FlowError{Code: ErrorEmailNotVerified}
	}
	usr, err := i.users.GetByEmail(ctx, id.Email)
	if err != nil {
		return types.IDV7{}, false, &FlowError{Code: ErrorUnknownAccount}
	}
	return usr.ID(), true, nil
}

// reauthCode returns the code that confirms it is the signed-in user, when
// the identity is theirs.
func (i *Instance) reauthCode(ctx context.Context, f flow, id Identity) (string, error) {
	userID, found, err := i.findIdentity(ctx, id)
	if err != nil {
		return "", err
	}
	if !found || userID != f.User.IDV7 {
		return "", &FlowError{Code: ErrorWrongAccount}
	}
	if isConnection(id.Provider) {
		usr, errGet := i.users.Get(ctx, userID)
		if errGet != nil {
			return "", fmt.Errorf("failed to read the account: %w", errGet)
		}
		if err = i.checkCovered(ctx, f.Workspace, id.Provider, usr.Email()); err != nil {
			return "", err
		}
	}
	return i.keepGrant(ctx, grant{Intent: IntentReauth, User: userID, Workspace: f.Workspace, Provider: id.Provider,
		Subject: id.Subject, Email: id.Email, MFA: id.MFA, RefreshToken: id.RefreshToken})
}

// flowError is an error of a sign-in, shown in its workspace.
func (i *Instance) flowError(ctx context.Context, f flow, code string) error {
	values := url.Values{"provider": {f.Provider}, "intent": {f.Intent}, "error": {code}}
	if f.Return != "" {
		values.Set("return", f.Return)
	}
	redirect, err := i.webCallback(ctx, f.Workspace, values)
	if err != nil {
		return err
	}
	return &FlowError{Code: code, Provider: f.Provider, redirect: redirect}
}

// webCallback is the web app's callback in a workspace, with values.
func (i *Instance) webCallback(ctx context.Context, workspace types.IDV7, values url.Values) (string, error) {
	link, err := i.workspaces.BuildLink(ctx, types.NewNullIDV7FromIDV7(&workspace), webCallback)
	if err != nil {
		return "", fmt.Errorf("failed to build the workspace's address: %w", err)
	}
	return link + "?" + values.Encode(), nil
}

// cleanReturn keeps a path of the web app, never an address elsewhere: no
// open redirect.
func cleanReturn(ret string) string {
	if len(ret) > maxReturn || !strings.HasPrefix(ret, "/") || strings.HasPrefix(ret, "//") ||
		strings.ContainsAny(ret, "\\\r\n\t") {
		return ""
	}
	return ret
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("failed to generate a random token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func flowKey(state string) string {
	return "signin_flow:" + hashToken(state)
}

func ticketKey(token string) string {
	return "signin_ticket:" + hashToken(token)
}

func usedKey(key string) string {
	return key + ":used"
}
