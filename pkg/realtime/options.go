package realtime

import (
	"log/slog"
	"net/http"
	"time"
)

// Option sets up a [Socket].
type Option func(*options)

// WithHTTPClient gives the client whose transport's TLS configuration the
// socket uses (a private certificate authority, for instance).
func WithHTTPClient(c *http.Client) Option {
	return func(o *options) {
		if c != nil {
			o.http = c
		}
	}
}

// WithHeader adds a header to the socket's opening request, such as
// User-Agent.
func WithHeader(key, value string) Option {
	return func(o *options) {
		o.header.Add(key, value)
	}
}

// WithLogger logs the socket's connections and disconnections.
func WithLogger(l *slog.Logger) Option {
	return func(o *options) {
		if l != nil {
			o.logger = l
		}
	}
}

// WithBackoff sets the delays between connection attempts: the first, and
// the longest it doubles up to (1 s and 5 min by default). A refusal that
// lasts (an Origin refused) waits ten times longer.
func WithBackoff(first, longest time.Duration) Option {
	return func(o *options) {
		if first > 0 && longest >= first {
			o.backoff = [2]time.Duration{first, longest}
		}
	}
}

// WithKeepalive sets how often the documents joined send their awareness
// again (30 s by default), to stay among their editors: under 45 s, after
// which the server drops a silent editor.
func WithKeepalive(d time.Duration) Option {
	return func(o *options) {
		if d > 0 {
			o.keepalive = d
		}
	}
}

// options are a socket's settings.
type options struct {
	http      *http.Client
	header    http.Header
	logger    *slog.Logger
	backoff   [2]time.Duration
	keepalive time.Duration
}

func defaultOptions() options {
	return options{
		http:      http.DefaultClient,
		header:    http.Header{},
		logger:    slog.New(slog.DiscardHandler),
		backoff:   [2]time.Duration{time.Second, 5 * time.Minute},
		keepalive: 30 * time.Second,
	}
}
