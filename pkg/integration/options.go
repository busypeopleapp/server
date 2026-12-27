package integration

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"time"

	"busypeople.tech/server/pkg/integration/internal/connect"
)

// Defaults of the options.
const (
	// DefaultWebhookConcurrency is how many webhook events a [Bot]
	// handles at once.
	DefaultWebhookConcurrency = 16
	// DefaultMaxRetryWait is the longest Retry-After a [Client] waits
	// for, with [WithRateLimitRetries].
	DefaultMaxRetryWait = time.Minute
	// defaultHTTPTimeout is the timeout of the default HTTP client.
	defaultHTTPTimeout = 30 * time.Second
	// schemeHTTP and schemeHTTPS are the URL schemes of the API.
	schemeHTTP  = "http"
	schemeHTTPS = "https"
)

// Option configures a [Bot] or a [Client].
type Option func(*options)

// WithHTTPClient sets the HTTP client of the setup exchange, the tokens,
// the REST API and the WebSocket's TLS configuration (from its
// [*http.Transport]). The default has a 30 s timeout.
func WithHTTPClient(c *http.Client) Option {
	return func(o *options) { o.http = c }
}

// WithLogger sets where the SDK logs what it cannot return: handlers'
// errors, the stream's reconnections. The default writes text to
// stderr.
func WithLogger(l *slog.Logger) Option {
	return func(o *options) { o.logger = l }
}

// WithRateLimitRetries makes a [Client] try a call refused for its rate
// limit (429) again, up to n times, after the Retry-After the server
// gives, when it is at most maxWait ([DefaultMaxRetryWait] when 0).
// Without it, the call answers an [*APIError] matching [ErrRateLimited].
func WithRateLimitRetries(n int, maxWait time.Duration) Option {
	return func(o *options) {
		o.rateLimitRetries = n
		o.maxRetryWait = maxWait
		if maxWait <= 0 {
			o.maxRetryWait = DefaultMaxRetryWait
		}
	}
}

// WithDeduper sets what drops the events already handled (the server
// delivers at least once). The default remembers the last
// [DefaultDedupeSize] event ids in memory; give a shared one when several
// processes serve the same installations.
func WithDeduper(d Deduper) Option {
	return func(o *options) { o.deduper = d }
}

// WithAPIURLCheck sets what accepts the API URL a setup request names,
// before the setup code is exchanged there. The setup page is public: an
// integration serving known servers only should accept only those. The
// default accepts https URLs, and http on a loopback address (a local
// server).
func WithAPIURLCheck(check func(apiURL string) error) Option {
	return func(o *options) { o.checkAPIURL = check }
}

// WithAddressCheck sets what accepts the addresses the SDK connects to: an
// error refuses one. An integration anyone can add from a server of their own
// needs it, or that server makes it connect to its own private network:
// [PublicAddress] accepts the public addresses only. Without it, every
// address is accepted.
//
// check gets the address itself, once the name is resolved and right before
// the connection, for each address tried and each redirect: an IPv4 one in
// its plain form, without a zone. It must be safe for concurrent use, and
// quick. It applies to the setup and settings exchanges, the tokens, the REST
// API, the realtime WebSocket and, in package call, the media server's
// WebSocket, the STUN and TURN servers and the addresses the media server
// gives for the audio. The errors of a refusal match [ErrAddressRefused].
//
// The SDK then connects by itself, never through a proxy, which would resolve
// the names in its place: neither the environment's nor the one of
// [WithHTTPClient]. That client's timeout, TLS configuration and other
// settings are kept, on a copy, but not its dialer. A client whose Transport
// is not an [*http.Transport] cannot be checked: all its calls are refused.
func WithAddressCheck(check func(addr netip.Addr) error) Option {
	return func(o *options) { o.checkAddress = check }
}

// WithOnInstall sets a function called once an installation's setup
// exchange succeeded and its credentials are saved, before the admin's
// browser is sent back. An error shows the admin a failed setup.
func WithOnInstall(fn func(ctx context.Context, in Installation) error) Option {
	return func(o *options) { o.onInstall = fn }
}

// WithSettings gives the integration a settings page ([SettingsPath], the
// manifest's settings_url): workspace admins open it from the integration's
// page in BusyPeople. fn is called once the server told who the admin is,
// and writes the answer: usually it opens a session of the integration's own
// (a cookie), then redirects to a URL without the code, which works once.
// See [Settings].
func WithSettings(fn func(w http.ResponseWriter, r *http.Request, s Settings)) Option {
	return func(o *options) { o.onSettings = fn }
}

// WithErrorHandler sets what is called with a handler's error; the
// default logs them. A webhook still answers 200 after an error, unless
// it wraps [ErrRetry].
func WithErrorHandler(fn func(ctx context.Context, e *Event, err error)) Option {
	return func(o *options) { o.onError = fn }
}

// WithWebhookConcurrency sets how many webhook events a [Bot] handles at
// once ([DefaultWebhookConcurrency] by default); past it, the webhooks
// wait, and their 10 s run meanwhile.
func WithWebhookConcurrency(n int) Option {
	return func(o *options) { o.concurrency = max(n, 1) }
}

// options are the settings of a [Bot] or a [Client].
type options struct {
	http             *http.Client
	logger           *slog.Logger
	rateLimitRetries int
	maxRetryWait     time.Duration
	deduper          Deduper
	checkAPIURL      func(string) error
	checkAddress     func(netip.Addr) error
	onInstall        func(context.Context, Installation) error
	onSettings       func(http.ResponseWriter, *http.Request, Settings)
	onError          func(context.Context, *Event, error)
	concurrency      int
}

// errAPIURL is an API URL the default check refuses.
var errAPIURL = errors.New("the API URL must be https (or http on a loopback address)")

// newOptions applies the options over the defaults.
func newOptions(opts []Option) *options {
	o := &options{
		maxRetryWait: DefaultMaxRetryWait,
		concurrency:  DefaultWebhookConcurrency,
		checkAPIURL:  defaultAPIURLCheck,
	}
	for _, opt := range opts {
		opt(o)
	}
	if o.http == nil {
		o.http = &http.Client{Timeout: defaultHTTPTimeout}
	}
	if o.checkAddress != nil {
		o.checkAddress = addressCheck(o.checkAddress)
		o.http = connect.Client(o.http, o.checkAddress, refuseAddress)
	}
	if o.logger == nil {
		o.logger = slog.New(slog.NewTextHandler(os.Stderr, nil))
	}
	if o.deduper == nil {
		o.deduper = NewMemoryDeduper(DefaultDedupeSize)
	}
	if o.onError == nil {
		logger := o.logger
		o.onError = func(ctx context.Context, e *Event, err error) {
			logger.ErrorContext(ctx, "integration handler failed",
				slog.String("event", e.ID), slog.String("type", string(e.Type)), slog.Any("error", err))
		}
	}
	return o
}

// defaultAPIURLCheck accepts https URLs, and http ones on a loopback
// address.
func defaultAPIURLCheck(apiURL string) error {
	u, err := url.Parse(apiURL)
	if err != nil || u.Host == "" || u.User != nil {
		return errAPIURL
	}
	switch u.Scheme {
	case schemeHTTPS:
		return nil
	case schemeHTTP:
		host := u.Hostname()
		if host == "localhost" {
			return nil
		}
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			return nil
		}
	}
	return errAPIURL
}
