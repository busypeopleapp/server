package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Headers the client sets on every request.
const (
	// HeaderClient tells what the client is, as <kind>/<version>
	// (desktop/1.2.3): the server names the session with it at sign-in,
	// and refuses an app older than the instance's minimum version of it
	// ([ErrAppUpdateRequired]).
	HeaderClient = "X-BusyPeople-Client"
	// HeaderDevice is the name of the device the app runs on, as its user
	// set it in their system ("Julien's MacBook Pro"), UTF-8 and
	// percent-encoded: it names the session's device (device_name) at
	// sign-in, and again at each refresh. A label, never trusted.
	HeaderDevice = "X-BusyPeople-Device"
	// HeaderWorkspace is the workspace the request is about.
	HeaderWorkspace = "X-BusyPeople-Workspace"
)

// New checks that the server at [WithURL] speaks the client's API, then
// returns the client. The server speaks it when its version has the same
// major as [Version], and the same minor or a later one; a server that is
// not a release (version 0.0.0) always does. Otherwise New returns a
// [*VersionError], which [errors.Is] matches with
// [ErrIncompatibleVersion]: [WithoutVersionCheck] skips the check, and the
// call.
func New(ctx context.Context, opts ...Option) (*ClientWithResponses, error) {
	o := &options{httpClient: http.DefaultClient, headers: http.Header{}}
	for _, opt := range opts {
		opt(o)
	}
	if o.url == "" {
		return nil, errors.New("busypeople api: no URL, give one with WithURL")
	}
	u, err := url.Parse(o.url)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("busypeople api: %q is not an http(s) URL", o.url)
	}

	c, err := newClientWithResponses(
		strings.TrimSuffix(o.url, "/"),
		withHTTPClient(&doer{http: o.httpClient, logger: o.logger}),
		withRequestEditorFn(o.edit),
	)
	if err != nil {
		return nil, fmt.Errorf("busypeople api: %w", err)
	}
	if o.skipVersionCheck {
		return c, nil
	}
	// Without the token: an expired one would refuse the call, while the
	// client is what refreshes it.
	res, err := c.MonitoringVersionGetWithResponse(context.WithValue(ctx, anonymousKey{}, true))
	if err != nil {
		return nil, fmt.Errorf("busypeople api: failed to get the server's version: %w", err)
	}
	if res.JSON200 == nil {
		return nil, errors.New("busypeople api: the server did not tell its version")
	}
	if !compatible(Version, res.JSON200.Version) {
		return nil, &VersionError{Client: Version, Server: res.JSON200.Version}
	}
	return c, nil
}

// anonymousKey marks the context of a request sent without the token.
type anonymousKey struct{}

// doer sends the requests through the caller's client, logs them, and
// turns every answer outside 2xx into an *APIError.
type doer struct {
	http   *http.Client
	logger Logger
}

// Do sends req.
func (d *doer) Do(req *http.Request) (*http.Response, error) {
	start := time.Now()
	res, err := d.http.Do(req)
	if d.logger != nil {
		args := []any{"method", req.Method, "path", req.URL.Path, "duration", time.Since(start)}
		if res != nil {
			args = append(args, "status", res.StatusCode)
		}
		if err != nil {
			args = append(args, "error", err)
		}
		d.logger.DebugContext(req.Context(), "busypeople api request", args...)
	}
	if err != nil {
		return nil, err
	}
	if res.StatusCode < http.StatusOK || res.StatusCode >= http.StatusMultipleChoices {
		return nil, newAPIError(res)
	}
	return res, nil
}

// compatible tells whether a server of version server speaks the API of a
// client of version client: the same major, and the same minor or a later
// one. A server that is not a release (0.0.0) speaks every one.
func compatible(client, server string) bool {
	s, ok := parseVersion(server)
	if !ok {
		return false
	}
	if s == [3]int{} {
		return true
	}
	c, ok := parseVersion(client)
	if !ok {
		return false
	}
	return s[0] == c[0] && s[1] >= c[1]
}

// parseVersion parses v1.2.3 (v optional, any pre-release or build after
// it ignored).
func parseVersion(v string) ([3]int, bool) {
	var out [3]int
	v = strings.TrimPrefix(v, "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) != len(out) {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}
