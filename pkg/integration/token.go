package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// maxRenewMargin is how long before its expiry a token is renewed, at
	// most; a fifth of its lifetime for shorter ones.
	maxRenewMargin = 5 * time.Minute
	// maxTokenAnswer is what is read of the token endpoint's answer.
	maxTokenAnswer = 64 << 10
)

// tokenSource gets an installation's access tokens (OAuth
// client_credentials), keeps the current one, and gets a new one before
// it expires. Concurrent callers share one request.
type tokenSource struct {
	http *http.Client
	in   Installation
	// lock is held while reading or renewing the token: a channel, so
	// waiting honors the context.
	lock    chan struct{}
	token   string
	renewAt time.Time
}

// newTokenSource creates the token source of an installation.
func newTokenSource(c *http.Client, in Installation) *tokenSource {
	return &tokenSource{http: c, in: in, lock: make(chan struct{}, 1)}
}

// get gives a valid access token, getting a new one when needed.
func (t *tokenSource) get(ctx context.Context) (string, error) {
	select {
	case t.lock <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	defer func() { <-t.lock }()
	if t.token != "" && time.Now().Before(t.renewAt) {
		return t.token, nil
	}
	token, lifetime, err := t.fetch(ctx)
	if err != nil {
		return "", err
	}
	t.token = token
	t.renewAt = time.Now().Add(lifetime - min(maxRenewMargin, lifetime/5))
	return token, nil
}

// invalidate drops a token the server refused, unless another one
// replaced it meanwhile.
func (t *tokenSource) invalidate(token string) {
	t.lock <- struct{}{}
	defer func() { <-t.lock }()
	if t.token == token {
		t.token = ""
	}
}

// fetch asks the token endpoint for a token: its value and lifetime.
func (t *tokenSource) fetch(ctx context.Context) (string, time.Duration, error) {
	form := url.Values{"grant_type": {"client_credentials"}}
	// G704: the token URL is the stored one, that the setup checked.
	credentials := strings.NewReader(form.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.in.TokenURL, credentials) //nolint:gosec // G704
	if err != nil {
		return "", 0, fmt.Errorf("failed to build the token request: %w", err)
	}
	// RFC 6749 2.3.1: the credentials are form-encoded, then sent as Basic.
	req.SetBasicAuth(url.QueryEscape(t.in.ID), url.QueryEscape(t.in.ClientSecret))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := t.http.Do(req) //nolint:gosec // G704: the stored token URL
	if err != nil {
		return "", 0, fmt.Errorf("failed to get an access token: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxTokenAnswer))
	if err != nil {
		return "", 0, fmt.Errorf("failed to read the access token: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		te := &TokenError{Status: resp.StatusCode, RetryAfter: retryAfter(resp.Header)}
		_ = json.Unmarshal(body, te)
		return "", 0, te
	}
	var answer struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err = json.Unmarshal(body, &answer); err != nil || answer.AccessToken == "" ||
		!strings.EqualFold(answer.TokenType, "bearer") || answer.ExpiresIn <= 0 {
		return "", 0, fmt.Errorf("failed to read the access token: unexpected answer (status %d)", resp.StatusCode)
	}
	return answer.AccessToken, time.Duration(answer.ExpiresIn) * time.Second, nil
}
