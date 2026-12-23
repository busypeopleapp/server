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

// Backoff is how the socket waits between connection attempts: from
// First, doubling up to Longest, give or take 20%. It starts over once a
// connection stayed open ResetAfter. A refusal that lasts (an Origin
// refused) waits SlowFactor times longer. A zero field keeps its default.
type Backoff struct {
	// First is the first delay (1 s by default).
	First time.Duration
	// Longest is the longest delay (5 min by default).
	Longest time.Duration
	// ResetAfter is how long a connection must stay open for the delays
	// to start over (1 min by default).
	ResetAfter time.Duration
	// SlowFactor lengthens the delays after a refusal that lasts (10 by
	// default).
	SlowFactor int
}

// WithBackoff sets the delays between connection attempts; see [Backoff].
// Longest below First is raised to it.
func WithBackoff(b Backoff) Option {
	return func(o *options) {
		if b.First > 0 {
			o.backoff.First = b.First
		}
		if b.Longest > 0 {
			o.backoff.Longest = b.Longest
		}
		o.backoff.Longest = max(o.backoff.Longest, o.backoff.First)
		if b.ResetAfter > 0 {
			o.backoff.ResetAfter = b.ResetAfter
		}
		if b.SlowFactor > 0 {
			o.backoff.SlowFactor = b.SlowFactor
		}
	}
}

// WithReadTimeout sets how long a connection may stay silent before it is
// dropped (60 s by default): above the server's ping period, 25 s.
func WithReadTimeout(d time.Duration) Option {
	return func(o *options) {
		if d > 0 {
			o.readTimeout = d
		}
	}
}

// WithWriteTimeout sets how long writing a frame may take (10 s by
// default); a [Socket.Send] whose context ends sooner takes that.
func WithWriteTimeout(d time.Duration) Option {
	return func(o *options) {
		if d > 0 {
			o.writeTimeout = d
		}
	}
}

// WithHandshakeTimeout sets how long opening a connection may take (30 s
// by default).
func WithHandshakeTimeout(d time.Duration) Option {
	return func(o *options) {
		if d > 0 {
			o.handshakeTimeout = d
		}
	}
}

// WithMaxFrameSize sets the largest frame read, in bytes (8 MiB by
// default): a larger one drops the connection.
func WithMaxFrameSize(n int64) Option {
	return func(o *options) {
		if n > 0 {
			o.maxFrame = n
		}
	}
}

// WithQueueSize sets how many frames wait for [Socket.OnFrame]'s handler
// before the socket stops reading (256 by default); the server closes a
// socket that does not read as too slow.
func WithQueueSize(n int) Option {
	return func(o *options) {
		if n > 0 {
			o.queueSize = n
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

// WithLastEventID sets the cursor the first connection catches up from: the
// [Socket.LastEventID] kept by an earlier run, for the same user. Empty, it
// catches up on nothing.
func WithLastEventID(id string) Option {
	return func(o *options) { o.lastEventID = id }
}

// options are a socket's settings.
type options struct {
	http             *http.Client
	header           http.Header
	logger           *slog.Logger
	backoff          Backoff
	keepalive        time.Duration
	readTimeout      time.Duration
	writeTimeout     time.Duration
	handshakeTimeout time.Duration
	maxFrame         int64
	queueSize        int
	lastEventID      string
}

func defaultOptions() options {
	return options{
		http:   http.DefaultClient,
		header: http.Header{},
		logger: slog.New(slog.DiscardHandler),
		backoff: Backoff{
			First: time.Second, Longest: 5 * time.Minute, ResetAfter: time.Minute, SlowFactor: 10,
		},
		keepalive:        30 * time.Second,
		readTimeout:      60 * time.Second,
		writeTimeout:     10 * time.Second,
		handshakeTimeout: 30 * time.Second,
		maxFrame:         8 << 20,
		queueSize:        256,
	}
}
