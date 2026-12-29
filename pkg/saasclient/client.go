package saasclient

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Errors the instance answers, as [*APIError] matching them with
// [errors.Is].
var (
	// ErrDisabled is a 403 SaaSDisabled: the instance refuses every SaaS
	// call until one of its admins turns its saas.enabled setting on.
	ErrDisabled = errors.New("the SaaS API is disabled on the instance")
	// ErrNotFound is a 404: no such workspace. An instance too old to have
	// the saas.enabled setting also answers it without public keys.
	ErrNotFound = errors.New("not found")
	// ErrConflict is a 409: a plan's name or a workspace's slug is taken,
	// a plan still has workspaces, a workspace was deleted too long ago to
	// restore, or the same thing was created at the same time.
	ErrConflict = errors.New("conflict")
	// ErrPlanQuota is a 403 PlanQuota: the plan has no room for the owner,
	// or the workspace has as many integrations as it may.
	ErrPlanQuota = errors.New("the plan has no room left")
	// ErrIntegrationsOff is a 403 IntegrationsOff: integrations are off on
	// the instance, in the workspace's plan, or because an admin of the
	// workspace turned them off. [APIError.Details] names which: instance,
	// plan or workspace.
	ErrIntegrationsOff = errors.New("integrations are off")
	// ErrManifest is a 422 ManifestUnreachable or InvalidManifest: the
	// integration's manifest can't be read, or isn't valid. It is an
	// ErrInvalid too.
	ErrManifest = errors.New("the integration's manifest can't be used")
	// ErrSetupFailed is a 502 IntegrationSetupFailed: the integration is in
	// the workspace, but did not confirm its setup. The same call tries it
	// again.
	ErrSetupFailed = errors.New("the integration's setup failed")
	// ErrInvalid is a 422: an invalid field, see [APIError.Fields].
	ErrInvalid = errors.New("invalid request")
	// ErrUnauthorized is a 401: the instance refused the token (an unknown
	// key, the wrong audience, a clock too far off).
	ErrUnauthorized = errors.New("the instance refused the token")
)

// APIError is an error answer of the instance.
type APIError struct {
	// Status is the HTTP status.
	Status int `json:"-"`
	// Type is the error's code: PlanQuota, Conflict, InvalidRequest...
	Type string `json:"type"`
	// Message is the instance's message.
	Message string `json:"message"`
	// Details are optional details.
	Details []string `json:"details,omitempty"`
	// Fields are the errors per field of an invalid request.
	Fields map[string][]string `json:"fields,omitempty"`
}

// Error describes the error.
func (e *APIError) Error() string {
	var b strings.Builder
	_, _ = fmt.Fprintf(&b, "busypeople saas: %d %s", e.Status, e.Type)
	if e.Message != "" {
		b.WriteString(": ")
		b.WriteString(e.Message)
	}
	for field, errs := range e.Fields {
		_, _ = fmt.Fprintf(&b, "; %s: %s", field, strings.Join(errs, ", "))
	}
	return b.String()
}

// Is matches the error with ErrDisabled, ErrNotFound, ErrConflict,
// ErrPlanQuota, ErrIntegrationsOff, ErrManifest, ErrSetupFailed, ErrInvalid and
// ErrUnauthorized.
func (e *APIError) Is(target error) bool {
	switch target {
	case ErrDisabled:
		return e.Status == http.StatusForbidden && e.Type == "SaaSDisabled"
	case ErrNotFound:
		return e.Status == http.StatusNotFound
	case ErrConflict:
		return e.Status == http.StatusConflict
	case ErrPlanQuota:
		return e.Status == http.StatusForbidden && e.Type == "PlanQuota"
	case ErrIntegrationsOff:
		return e.Status == http.StatusForbidden && e.Type == "IntegrationsOff"
	case ErrManifest:
		return e.Type == "ManifestUnreachable" || e.Type == "InvalidManifest"
	case ErrSetupFailed:
		return e.Type == "IntegrationSetupFailed"
	case ErrInvalid:
		return e.Status == http.StatusUnprocessableEntity
	case ErrUnauthorized:
		return e.Status == http.StatusUnauthorized
	default:
		return false
	}
}

// Client calls the /saas routes of one instance.
type Client struct {
	apiURL   string
	audience string
	key      ed25519.PrivateKey
	http     *http.Client
	now      func() time.Time
}

// New is a client of the instance whose API is at apiURL (such as
// https://api.example.com), signing its tokens with key for audience, the
// instance's address: its common.app_domain setting with its scheme (such
// as https://example.com). A nil httpClient is [http.DefaultClient]: give one
// with a timeout.
func New(apiURL, audience string, key ed25519.PrivateKey, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	return &Client{
		apiURL:   strings.TrimSuffix(apiURL, "/"),
		audience: strings.TrimSuffix(audience, "/"),
		key:      key,
		http:     httpClient,
		now:      time.Now,
	}
}

// do sends a request with in as its JSON body, reads a JSON answer into out
// and returns the status. An answer of 400 or more is an *APIError.
func (c *Client) do(ctx context.Context, method, path string, in, out any) (int, error) {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return 0, fmt.Errorf("failed to encode the request: %w", err)
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.apiURL+path, body)
	if err != nil {
		return 0, fmt.Errorf("failed to make the request: %w", err)
	}
	tok, err := token(c.key, c.audience, c.now())
	if err != nil {
		return 0, err
	}
	req.Header.Set(HeaderName, tok)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	res, err := c.http.Do(req)
	if err != nil {
		return 0, fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return res.StatusCode, fmt.Errorf("%s %s: failed to read the answer: %w", method, path, err)
	}
	if res.StatusCode >= http.StatusBadRequest {
		apiErr := &APIError{Status: res.StatusCode}
		if json.Unmarshal(data, apiErr) != nil || apiErr.Type == "" {
			apiErr.Type = http.StatusText(res.StatusCode)
		}
		return res.StatusCode, apiErr
	}
	if out != nil && res.StatusCode != http.StatusNoContent {
		if err = json.Unmarshal(data, out); err != nil {
			return res.StatusCode, fmt.Errorf("%s %s: failed to decode the answer: %w", method, path, err)
		}
	}
	return res.StatusCode, nil
}
