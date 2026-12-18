package oauth

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"time"

	"busypeople.tech/server/pkg/types"
)

// Lifetimes of what the cache keeps.
const (
	// RequestLifetime is how long an authorization request waits for the
	// user's answer.
	RequestLifetime = 10 * time.Minute
	// codeLifetime is how long an authorization code may be exchanged.
	codeLifetime   = 5 * time.Minute
	requestIDBytes = 24
	codeBytes      = 32
	// maxStateLength bounds the client's state.
	maxStateLength = 1024
)

// AuthorizeParams is an authorization request (RFC 6749 §4.1.1, with PKCE
// and RFC 8707's resource).
type AuthorizeParams struct {
	Workspace           types.IDV7
	ResponseType        string
	ClientID            string
	RedirectURI         string
	Scope               string
	State               string
	CodeChallenge       string
	CodeChallengeMethod string
	// Resource is the name of the registered resource the client asks
	// for, which the caller found from the `resource` parameter's URL.
	Resource string
	// Issuer is the workspace's issuer, given back with the code (RFC
	// 9207).
	Issuer string
}

// Request is an authorization request waiting for the user's answer.
// Resource is the name of the resource asked for.
type Request struct {
	ID            string     `json:"id"`
	Workspace     types.IDV7 `json:"workspace"`
	Client        types.IDV7 `json:"client"`
	RedirectURI   string     `json:"redirect_uri"`
	Scopes        []Scope    `json:"scopes"`
	State         string     `json:"state"`
	CodeChallenge string     `json:"code_challenge"`
	Resource      string     `json:"resource"`
	Issuer        string     `json:"issuer"`
}

// AnswerParams is the user's answer to an authorization request.
type AnswerParams struct {
	ID        string
	Workspace types.IDV7
	User      types.IDV7
	Approve   bool
	// Scopes approved: nil for every scope asked.
	Scopes []Scope
}

// Availability tells whether a resource can be used in a workspace, and why
// not.
type Availability struct {
	Available bool
	// Reason is [ReasonPlan] or [ReasonDisabled] when not available.
	Reason string
}

// code is what an authorization code stands for, in the cache.
type code struct {
	Workspace     types.IDV7 `json:"workspace"`
	Client        types.IDV7 `json:"client"`
	User          types.IDV7 `json:"user"`
	Scopes        []Scope    `json:"scopes"`
	RedirectURI   string     `json:"redirect_uri"`
	CodeChallenge string     `json:"code_challenge"`
	Resource      string     `json:"resource"`
}

// Authorize checks an authorization request and keeps it
// [RequestLifetime] for the user to answer on the consent page.
//
// [ErrInvalidClient] and [ErrInvalidRedirectURI] are told to the user,
// never to the redirect URI; the other errors are sent to the client
// through it ([ErrorCode]).
func (i *Instance) Authorize(ctx context.Context, p AuthorizeParams) (Request, Client, error) {
	c, err := i.Client(ctx, p.ClientID)
	if err != nil {
		return Request{}, Client{}, err
	}
	if p.RedirectURI == "" {
		if len(c.RedirectURIs) != 1 {
			return Request{}, c, ErrInvalidRedirectURI
		}
		p.RedirectURI = c.RedirectURIs[0]
	}
	if !c.AllowsRedirect(p.RedirectURI) {
		return Request{}, c, ErrInvalidRedirectURI
	}
	if p.ResponseType != "code" {
		return Request{}, c, ErrUnsupportedResponseType
	}
	if p.CodeChallengeMethod != "S256" || len(p.CodeChallenge) < 43 || len(p.CodeChallenge) > 128 {
		return Request{}, c, fmt.Errorf(
			"%w: a code_challenge with code_challenge_method S256 is required",
			ErrInvalidRequest,
		)
	}
	if len(p.State) > maxStateLength {
		return Request{}, c, fmt.Errorf("%w: state too long", ErrInvalidRequest)
	}
	spec, err := Resource(p.Resource)
	if err != nil {
		return Request{}, c, fmt.Errorf("%w: %w", ErrInvalidTarget, err)
	}
	scopes, err := spec.ParseScopes(p.Scope)
	if err != nil {
		return Request{}, c, err
	}
	id, err := randomToken(requestIDBytes)
	if err != nil {
		return Request{}, c, err
	}
	r := Request{
		ID: id, Workspace: p.Workspace, Client: c.ID, RedirectURI: p.RedirectURI, Scopes: scopes,
		State: p.State, CodeChallenge: p.CodeChallenge, Resource: spec.Name, Issuer: p.Issuer,
	}
	if err = i.cache.Set(ctx, requestKey(id), r, RequestLifetime); err != nil {
		return Request{}, c, fmt.Errorf("failed to keep the authorization request: %w", err)
	}
	ServerAuthorizationsTotal.Inc("started")
	return r, c, nil
}

// ConsentURL is the consent page of a request, on its workspace's
// subdomain, where the web app's session lives.
func (i *Instance) ConsentURL(ctx context.Context, r Request) (string, error) {
	return i.workspaces.BuildLink(
		ctx,
		types.NewNullIDV7FromIDV7(&r.Workspace),
		"/consent?request="+url.QueryEscape(r.ID),
	)
}

// Request returns an authorization request waiting for an answer, with its
// client and the hash of its logo ([Client.LogoHash]).
func (i *Instance) Request(ctx context.Context, id string) (Request, Client, error) {
	r, c, err := i.pendingRequest(ctx, id)
	if err != nil {
		return Request{}, Client{}, err
	}
	i.withLogoState(ctx, &c)
	return r, c, nil
}

// Answer records the user's answer to an authorization request, once, and
// returns where to send the browser: the client's redirect URI, with a
// code when approved.
//
// The request must be of the user's workspace ([ErrOtherWorkspace]). An
// approval needs the resource available ([ErrUnavailable]), and scopes
// among those asked, with the resource's base scope ([ErrInvalidScope]).
func (i *Instance) Answer(ctx context.Context, p AnswerParams) (string, error) {
	r, _, err := i.pendingRequest(ctx, p.ID)
	if err != nil {
		return "", err
	}
	if r.Workspace != p.Workspace {
		return "", ErrOtherWorkspace
	}
	scopes := r.Scopes
	if p.Approve {
		if scopes, err = approvedScopes(r.Resource, r.Scopes, p.Scopes); err != nil {
			return "", err
		}
		if err = i.RequireAvailable(ctx, r.Resource, r.Workspace); err != nil {
			return "", err
		}
	}
	if i.cache.Incr(ctx, requestKey(r.ID)+":answered", RequestLifetime) != 1 {
		return "", ErrRequestAnswered
	}
	defer i.cache.Delete(ctx, requestKey(r.ID))

	values := url.Values{}
	if r.State != "" {
		values.Set("state", r.State)
	}
	values.Set("iss", r.Issuer)
	if !p.Approve {
		ServerAuthorizationsTotal.Inc("denied")
		values.Set("error", "access_denied")
		return withQuery(r.RedirectURI, values)
	}
	c, err := randomToken(codeBytes)
	if err != nil {
		return "", err
	}
	if err = i.cache.Set(ctx, codeKey(c), code{
		Workspace: r.Workspace, Client: r.Client, User: p.User, Scopes: scopes,
		RedirectURI: r.RedirectURI, CodeChallenge: r.CodeChallenge, Resource: r.Resource,
	}, codeLifetime); err != nil {
		return "", fmt.Errorf("failed to keep the authorization code: %w", err)
	}
	ServerAuthorizationsTotal.Inc("approved")
	values.Set("code", c)
	return withQuery(r.RedirectURI, values)
}

// approvedScopes checks the approved scopes: a subset of those asked, with
// the resource's base scope; nil approves those asked.
func approvedScopes(resource string, asked, approved []Scope) ([]Scope, error) {
	if approved == nil {
		return asked, nil
	}
	spec, err := Resource(resource)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(approved, spec.BaseScope()) {
		return nil, fmt.Errorf("%w: %s is always approved", ErrInvalidScope, spec.BaseScope())
	}
	for _, s := range approved {
		if !slices.Contains(asked, s) {
			return nil, fmt.Errorf("%w: %s was not asked", ErrInvalidScope, s)
		}
		if needed, ok := spec.Needs[s]; ok && !slices.Contains(approved, needed) {
			return nil, fmt.Errorf("%w: %s needs %s", ErrInvalidScope, s, needed)
		}
	}
	return spec.Normalize(approved), nil
}

// withQuery adds parameters to a redirect URI's query.
func withQuery(uri string, values url.Values) (string, error) {
	u, err := url.Parse(uri)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidRedirectURI, err)
	}
	q := u.Query()
	maps.Copy(q, values)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// pendingRequest returns an authorization request waiting for an answer,
// with its client.
func (i *Instance) pendingRequest(ctx context.Context, id string) (Request, Client, error) {
	var r Request
	if id == "" || i.cache.Get(ctx, requestKey(id), &r) != nil || r.ID != id {
		return Request{}, Client{}, ErrNoSuchRequest
	}
	c, err := i.clientByID(ctx, r.Client)
	if err != nil {
		return Request{}, Client{}, err
	}
	return r, c, nil
}

func requestKey(id string) string {
	return "oauth:request:" + id
}

func codeKey(c string) string {
	return fmt.Sprintf("oauth:code:%x", hashToken(c))
}
