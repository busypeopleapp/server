package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

const (
	// maxAnswer is what a [Client] reads of an answer.
	maxAnswer = 32 << 20
	// maxErrorAnswer is what it reads of an error answer.
	maxErrorAnswer = 1 << 20
)

// errBadPath is a path that is not one of the API's.
var errBadPath = errors.New("the path must start with a single /")

// Client calls the REST API as an installation's bot. It gets the access
// tokens, renews them before they expire, and once more when the server
// refuses one. It is safe for concurrent use.
type Client struct {
	in     Installation
	opts   *options
	tokens *tokenSource
}

// NewClient creates the client of an installation. A [Bot] creates them
// itself ([Bot.Client], [Event.Client]).
func NewClient(in Installation, opts ...Option) *Client {
	return newClient(in, newOptions(opts))
}

// newClient creates a client with options.
func newClient(in Installation, o *options) *Client {
	return &Client{in: in, opts: o, tokens: newTokenSource(o.http, in)}
}

// Installation is the installation the client acts for.
func (c *Client) Installation() Installation {
	return c.in
}

// HTTPClient is the HTTP client the calls go through
// ([WithHTTPClient]); with [WithAddressCheck], the copy that checks the
// addresses.
func (c *Client) HTTPClient() *http.Client {
	return c.opts.http
}

// AddressCheck is the check of [WithAddressCheck], for connections the
// client does not make: its errors match [ErrAddressRefused]. Nil without
// one.
func (c *Client) AddressCheck() func(addr netip.Addr) error {
	return c.opts.checkAddress
}

// Logger is where the client logs ([WithLogger]).
func (c *Client) Logger() *slog.Logger {
	return c.opts.logger
}

// Token gives a valid access token, for calls the client does not make.
func (c *Client) Token(ctx context.Context) (string, error) {
	return c.tokens.get(ctx)
}

// Do calls the API: method on path (from the API's root, such as
// /chats/{id}/messages, with its query), with in as the JSON body when
// not nil, decoding the JSON answer into out when not nil. An error
// answer is an [*APIError]; a refused token is renewed and the call made
// once more.
func (c *Client) Do(ctx context.Context, method, path string, in, out any) error {
	return c.do(ctx, method, path, nil, in, out)
}

// do is [Client.Do] with request headers.
func (c *Client) do(ctx context.Context, method, path string, header http.Header, in, out any) error {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		return fmt.Errorf("%w: %q", errBadPath, path)
	}
	var body []byte
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return fmt.Errorf("failed to encode the request: %w", err)
		}
	}
	return c.retry(ctx, func(token string) error {
		return c.send(ctx, method, path, header, token, body, out)
	}, func() bool { return true })
}

// retry makes a call with an access token, renewed once when the server
// refuses it, and again after a rate limit ([WithRateLimitRetries]), as long
// as again tells the call can be made again.
func (c *Client) retry(ctx context.Context, call func(token string) error, again func() bool) error {
	renewed, retries := false, 0
	for {
		token, err := c.tokens.get(ctx)
		if err != nil {
			return err
		}
		err = call(token)
		apiErr, ok := errors.AsType[*APIError](err)
		switch {
		case !ok:
			return err
		case apiErr.Status == http.StatusUnauthorized && !renewed:
			c.tokens.invalidate(token)
			if !again() {
				return err
			}
			renewed = true
		case apiErr.Status == http.StatusTooManyRequests && retries < c.opts.rateLimitRetries &&
			apiErr.RetryAfter <= c.opts.maxRetryWait:
			if !again() {
				return err
			}
			retries++
			if err = sleep(ctx, max(apiErr.RetryAfter, time.Second)); err != nil {
				return err
			}
		default:
			return err
		}
	}
}

// send makes one call.
func (c *Client) send(
	ctx context.Context,
	method, path string,
	header http.Header,
	token string,
	body []byte,
	out any,
) error {
	req, err := c.request(ctx, method, path, token)
	if err != nil {
		return err
	}
	maps.Copy(req.Header, header)
	if body != nil {
		req.Body, req.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
		req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }
		req.Header.Set("Content-Type", "application/json")
	}
	return c.answer(c.opts.http, req, path, out)
}

// request prepares a call, without its body.
func (c *Client) request(ctx context.Context, method, path, token string) (*http.Request, error) {
	// G704: the API URL is the stored one, that the setup checked.
	req, err := http.NewRequestWithContext(ctx, method, c.in.APIURL+path, nil) //nolint:gosec // G704
	if err != nil {
		return nil, fmt.Errorf("failed to build the request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	return req, nil
}

// answer sends a call and decodes its answer into out when not nil.
func (c *Client) answer(client *http.Client, req *http.Request, path string, out any) error {
	resp, err := client.Do(req) //nolint:gosec // G704: the stored API URL
	if err != nil {
		return fmt.Errorf("failed to call %s %s: %w", req.Method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return readAPIError(resp)
	}
	if out == nil || resp.StatusCode == http.StatusNoContent {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxAnswer))
		return nil
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, maxAnswer)).Decode(out); err != nil {
		return fmt.Errorf("failed to decode the answer of %s %s: %w", req.Method, path, err)
	}
	return nil
}

// readAPIError reads an error answer.
func readAPIError(resp *http.Response) *APIError {
	e := &APIError{Status: resp.StatusCode}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorAnswer))
	_ = json.Unmarshal(b, e)
	if e.Type == "" {
		e.Type = http.StatusText(resp.StatusCode)
	}
	e.RetryAfter = retryAfter(resp.Header)
	return e
}

// retryAfter reads a Retry-After header, in seconds or a date: 0 without one.
func retryAfter(h http.Header) time.Duration {
	v := h.Get("Retry-After")
	if s, err := strconv.Atoi(v); err == nil && s >= 0 {
		return time.Duration(s) * time.Second
	}
	if at, err := http.ParseTime(v); err == nil {
		return max(time.Until(at), 0)
	}
	return 0
}

// sleep waits d, or until the context ends.
func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
