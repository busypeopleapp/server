package api

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// Logger is what [WithLogger] logs to: an [*slog.Logger] is one.
type Logger interface {
	DebugContext(ctx context.Context, msg string, args ...any)
}

// Option is an option of [New].
type Option func(*options)

// WithURL is the address of the server's API, such as
// https://api.example.com. Required.
func WithURL(u string) Option {
	return func(o *options) { o.url = u }
}

// WithHTTPClient is the client requests go through, [http.DefaultClient]
// by default: give one with a timeout.
func WithHTTPClient(c *http.Client) Option {
	return func(o *options) {
		if c != nil {
			o.httpClient = c
		}
	}
}

// WithToken is the session's token, sent as Authorization: Bearer on every
// request. See [WithTokenFunc] for a token that changes.
func WithToken(token string) Option {
	return WithTokenFunc(func(context.Context) (string, error) { return token, nil })
}

// WithTokenFunc gives the session's token of each request, such as the
// latest one a refresh returned; none is sent when it is empty.
func WithTokenFunc(f func(ctx context.Context) (string, error)) Option {
	return func(o *options) { o.token = f }
}

// WithClientName tells what the client is, as <kind>/<version>: web,
// desktop, android, iphone or ipad, then its version (desktop/1.2.3,
// desktop/dev). Sent as X-BusyPeople-Client on every request.
func WithClientName(name string) Option {
	return WithHeader(HeaderClient, name)
}

// WithDeviceName is the name of the device the app runs on, as its user
// set it in their system ("Julien's MacBook Pro"), so that they can tell
// their sessions apart. Sent percent-encoded as X-BusyPeople-Device on
// every request: the server keeps it on the session at sign-in, and
// renames it at a refresh. Empty sends none.
func WithDeviceName(name string) Option {
	if name == "" {
		return func(*options) {}
	}
	return WithHeader(HeaderDevice, url.PathEscape(name))
}

// WithWorkspace is the workspace requests are about, sent as
// X-BusyPeople-Workspace on every request, unless a call's params give
// another.
func WithWorkspace(id string) Option {
	return WithHeader(HeaderWorkspace, id)
}

// WithHeader sets a header on every request, unless the call sets it.
func WithHeader(key, value string) Option {
	return func(o *options) { o.headers.Set(key, value) }
}

// WithLogger logs every request at debug level: its method, path, status,
// duration and error. Never its query, headers or bodies, which may hold
// tokens.
func WithLogger(l Logger) Option {
	return func(o *options) { o.logger = l }
}

// WithoutVersionCheck makes [New] trust the server's version without
// asking it.
func WithoutVersionCheck() Option {
	return func(o *options) { o.skipVersionCheck = true }
}

// options are what the options of New set.
type options struct {
	url              string
	httpClient       *http.Client
	token            func(ctx context.Context) (string, error)
	headers          http.Header
	logger           Logger
	skipVersionCheck bool
}

// edit sets the headers of every request, after the call's own: those the
// call set are kept.
func (o *options) edit(ctx context.Context, req *http.Request) error {
	for key, values := range o.headers {
		if req.Header.Get(key) == "" && len(values) > 0 {
			req.Header.Set(key, values[0])
		}
	}
	if anonymous, _ := ctx.Value(anonymousKey{}).(bool); anonymous {
		return nil
	}
	if o.token == nil || req.Header.Get("Authorization") != "" {
		return nil
	}
	token, err := o.token(ctx)
	if err != nil {
		return fmt.Errorf("busypeople api: failed to get the token: %w", err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return nil
}
