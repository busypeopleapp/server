package integration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// The realtime WebSocket's frames and close codes an integration's socket
// gets.
const (
	frameEvent = "integration.event"
	frameGap   = "integration.gap"
	frameReady = "integration.ready"
	frameError = "error"
	framePing  = "ping"

	// CloseRevoked closes the socket of an installation removed, or whose
	// secret changed: a new token tells which.
	CloseRevoked = 4401
	// CloseIntegrationsOff closes the sockets while integrations are off
	// for the workspace, or of a workspace deleted.
	CloseIntegrationsOff = 4403
	// CloseTooManySockets refuses a socket past the 5 an installation may
	// hold open.
	CloseTooManySockets = 4429
)

// Timings of the stream.
const (
	// pingPeriod is how often the stream pings the server.
	pingPeriod = 25 * time.Second
	// readTimeout is how long a socket may stay silent: the server pings
	// every 25 s.
	readTimeout = 60 * time.Second
	// writeTimeout is how long a write may take.
	writeTimeout = 10 * time.Second
	// handshakeTimeout is how long opening a socket may take.
	handshakeTimeout = 30 * time.Second
	// maxFrame is the largest frame read.
	maxFrame = 8 << 20
	// queueSize is how many events wait for the handlers before the
	// socket stops reading.
	queueSize = 256
	// stableAfter is how long a socket must stay open for the backoff to
	// start over.
	stableAfter = time.Minute
)

// Backoffs of the stream: the first delay, and the longest.
var (
	// shortBackoff follows a lost connection or a server stopping.
	shortBackoff = [2]time.Duration{time.Second, 5 * time.Minute}
	// longBackoff follows a refusal that lasts: integrations off, too
	// many sockets, no realtime on the server.
	longBackoff = [2]time.Duration{30 * time.Second, 10 * time.Minute}
)

// Gap tells the stream may have missed events: the last event id it had
// is no longer stored on the server (older than its retention), so it
// went on from the newest. Read the state through the API.
type Gap struct {
	// Installation is the installation's id.
	Installation string
	// LastEventID is the last event the stream had.
	LastEventID string
	// Client is the installation's client, to read the state.
	Client *Client
}

// Stream receives the events of every installation over the realtime
// WebSocket, until ctx ends: one socket per installation of the store,
// and one more for each installation set up meanwhile. Each socket gets
// tickets with the installation's token, pings, reconnects with a
// backoff, and catches up from the last event handled (kept in the store
// when it is a [CursorStore]), so a restart loses nothing within the
// server's retention (7 days). The events of an installation are handled
// in order, by the same handlers as webhooks; a socket whose
// installation was removed stops. It returns ctx's error, or the store's
// when it cannot list the installations.
func (b *Bot) Stream(ctx context.Context) error {
	s := &streamer{bot: b, ctx: ctx, sockets: map[string]*socket{}}
	b.mtx.Lock()
	if b.stream != nil {
		b.mtx.Unlock()
		return errStreaming
	}
	b.stream = s
	b.mtx.Unlock()
	defer func() {
		b.mtx.Lock()
		b.stream = nil
		b.mtx.Unlock()
	}()

	list, err := b.store.List(ctx)
	if err != nil {
		s.stopAll()
		return fmt.Errorf("failed to list the installations: %w", err)
	}
	for _, in := range list {
		s.start(in.ID)
	}
	<-ctx.Done()
	s.stopAll()
	return ctx.Err()
}

// errStreaming is a second [Bot.Stream] at once.
var errStreaming = errors.New("the bot is already streaming")

// streamer runs the sockets of [Bot.Stream].
type streamer struct {
	bot *Bot
	ctx context.Context //nolint:containedctx // the stream's, for the sockets started later
	mtx sync.Mutex
	// sockets are the running sockets, by installation.
	sockets map[string]*socket
	stopped bool
	wg      sync.WaitGroup
}

// socket is the loop of an installation's socket.
type socket struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// closeInfo is how a socket ended.
type closeInfo struct {
	// code is the close code; 0 when the connection failed otherwise.
	code int
	// ready tells the server caught the socket up.
	ready bool
	// openedAt is when the socket opened.
	openedAt time.Time
}

// streamItem is what the reader hands the handlers, in order: an event
// or a gap.
type streamItem struct {
	event *Event
	gap   string
}

// frame is a frame of the realtime WebSocket.
type frame struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data,omitempty"`
}

// start starts (or restarts, with new credentials) the socket of an
// installation. A socket it replaces stops first.
func (s *streamer) start(id string) {
	s.mtx.Lock()
	if s.stopped {
		s.mtx.Unlock()
		return
	}
	old := s.sockets[id]
	ctx, cancel := context.WithCancel(s.ctx)
	sock := &socket{cancel: cancel, done: make(chan struct{})}
	s.sockets[id] = sock
	s.wg.Add(1)
	s.mtx.Unlock()
	go func() {
		defer s.wg.Done()
		defer close(sock.done)
		if old != nil {
			old.cancel()
			<-old.done
		}
		s.bot.runSocket(ctx, id)
		s.mtx.Lock()
		if s.sockets[id] == sock {
			delete(s.sockets, id)
		}
		s.mtx.Unlock()
	}()
}

// stopAll stops every socket and waits for them.
func (s *streamer) stopAll() {
	s.mtx.Lock()
	s.stopped = true
	for _, sock := range s.sockets {
		sock.cancel()
	}
	s.mtx.Unlock()
	s.wg.Wait()
}

// runSocket keeps an installation's socket open until ctx ends or the
// installation stops: removed, or its credentials refused.
func (b *Bot) runSocket(ctx context.Context, id string) {
	log := b.opts.logger.With(slog.String("installation", id))
	attempt := 0
	for ctx.Err() == nil {
		c, err := b.Client(ctx, id)
		if errors.Is(err, ErrNoInstallation) {
			log.InfoContext(ctx, "installation gone: its socket stops")
			return
		}
		var info closeInfo
		if err == nil {
			info, err = b.connect(ctx, c)
		}
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, ErrInvalidClient) && !b.reloadClient(ctx, c) {
			log.WarnContext(ctx, "installation refused (removed, or its secret changed): its socket stops"+
				" until it is set up again", slog.Any("error", err))
			return
		}
		if info.ready && time.Since(info.openedAt) >= stableAfter {
			attempt = 0
		}
		delay := backoff(retryPolicy(info.code, err), attempt)
		attempt++
		log.InfoContext(ctx, "realtime socket closed, reconnecting",
			slog.Int("code", info.code), slog.Any("error", err), slog.Duration("in", delay))
		if sleep(ctx, delay) != nil {
			return
		}
	}
}

// reloadClient drops a client whose credentials were refused when the
// store holds newer ones (set up again by another process): true to try
// again with them.
func (b *Bot) reloadClient(ctx context.Context, c *Client) bool {
	in, err := b.store.Get(ctx, c.in.ID)
	if err != nil || in.ClientSecret == c.in.ClientSecret {
		return false
	}
	b.mtx.Lock()
	if b.clients[in.ID] == c {
		delete(b.clients, in.ID)
	}
	b.mtx.Unlock()
	return true
}

// connect opens a socket and reads it until it closes.
func (b *Bot) connect(ctx context.Context, c *Client) (closeInfo, error) {
	ticket, err := c.RealtimeTicket(ctx)
	if err != nil {
		return closeInfo{}, err
	}
	last := b.lastEventID(ctx, c.in.ID)
	u, err := socketURL(c.in.APIURL, ticket.Ticket, last)
	if err != nil {
		return closeInfo{}, err
	}
	dialer := websocket.Dialer{HandshakeTimeout: handshakeTimeout, Proxy: http.ProxyFromEnvironment}
	if t, ok := b.opts.http.Transport.(*http.Transport); ok && t.TLSClientConfig != nil {
		dialer.TLSClientConfig = t.TLSClientConfig.Clone()
	}
	conn, resp, err := dialer.DialContext(ctx, u, nil)
	if resp != nil && resp.Body != nil {
		defer func() { _ = resp.Body.Close() }()
	}
	if err != nil {
		if resp != nil {
			apiErr := readAPIError(resp)
			if apiErr.Status == http.StatusBadRequest && last != "" {
				// The server refused the last event id: start over without it.
				b.setLastEventID(ctx, c.in.ID, "")
			}
			return closeInfo{}, apiErr
		}
		return closeInfo{}, fmt.Errorf("failed to open the realtime socket: %w", err)
	}
	return b.read(ctx, c, conn)
}

// read reads a socket until it closes, handing the events to a goroutine
// that handles them in order, while another pings the server.
func (b *Bot) read(ctx context.Context, c *Client, conn *websocket.Conn) (closeInfo, error) {
	info := closeInfo{openedAt: time.Now()}
	conn.SetReadLimit(maxFrame)
	_ = conn.SetReadDeadline(time.Now().Add(readTimeout))
	conn.SetPingHandler(func(data string) error {
		_ = conn.SetReadDeadline(time.Now().Add(readTimeout))
		return conn.WriteControl(websocket.PongMessage, []byte(data), time.Now().Add(writeTimeout))
	})

	items := make(chan streamItem, queueSize)
	handled := make(chan struct{})
	go func() {
		defer close(handled)
		for it := range items {
			b.handleStreamItem(ctx, c, it)
		}
	}()
	stop := make(chan struct{})
	pinged := make(chan struct{})
	go func() {
		defer close(pinged)
		b.ping(ctx, conn, stop)
	}()

	var err error
	for {
		var data []byte
		if _, data, err = conn.ReadMessage(); err != nil {
			break
		}
		_ = conn.SetReadDeadline(time.Now().Add(readTimeout))
		var f frame
		if json.Unmarshal(data, &f) != nil {
			continue
		}
		switch f.Type {
		case frameEvent:
			e, errDecode := decodeEvent(f.Data)
			if errDecode != nil {
				b.opts.logger.WarnContext(ctx, "unreadable realtime event", slog.Any("error", errDecode))
				continue
			}
			items <- streamItem{event: e}
		case frameGap:
			var g struct {
				LastEventID string `json:"last_event_id"`
			}
			_ = json.Unmarshal(f.Data, &g)
			items <- streamItem{gap: g.LastEventID}
		case frameReady:
			info.ready = true
		case frameError:
			b.opts.logger.WarnContext(ctx, "realtime error frame", slog.String("data", string(f.Data)))
		}
	}
	close(stop)
	<-pinged
	_ = conn.Close()
	close(items)
	<-handled
	if ce, ok := errors.AsType[*websocket.CloseError](err); ok {
		info.code = ce.Code
		return info, nil
	}
	return info, fmt.Errorf("realtime socket lost: %w", err)
}

// ping pings the server until stop, and closes the socket when ctx
// ends.
func (b *Bot) ping(ctx context.Context, conn *websocket.Conn, stop chan struct{}) {
	ticker := time.NewTicker(pingPeriod)
	defer ticker.Stop()
	ping, _ := json.Marshal(frame{Type: framePing})
	for {
		select {
		case <-stop:
			return
		case <-ctx.Done():
			_ = conn.WriteControl(websocket.CloseMessage,
				websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(writeTimeout))
			_ = conn.Close()
			return
		case <-ticker.C:
			_ = conn.SetWriteDeadline(time.Now().Add(writeTimeout))
			if conn.WriteMessage(websocket.TextMessage, ping) != nil {
				_ = conn.Close()
				return
			}
		}
	}
}

// handleStreamItem handles an event of the socket (unless handled
// already), then keeps its id as the last one; or tells the gap
// handlers.
func (b *Bot) handleStreamItem(ctx context.Context, c *Client, it streamItem) {
	if ctx.Err() != nil {
		// Stopping: the event is left for the next socket to catch up.
		return
	}
	if it.event == nil {
		b.mtx.RLock()
		gaps := b.gaps
		b.mtx.RUnlock()
		g := &Gap{Installation: c.in.ID, LastEventID: it.gap, Client: c}
		for _, fn := range gaps {
			if err := fn(ctx, g); err != nil {
				b.opts.logger.ErrorContext(ctx, "gap handler failed",
					slog.String("installation", c.in.ID), slog.Any("error", err))
			}
		}
		return
	}
	e := it.event
	if !b.opts.deduper.Seen(ctx, e.Integration, e.ID) {
		// A retry asked for cannot be had here: the socket moves on.
		b.handle(ctx, e)
		b.opts.deduper.Handled(ctx, e.Integration, e.ID)
	}
	if e.Type != EventInstallationDeleted {
		b.setLastEventID(ctx, c.in.ID, e.ID)
	}
}

// lastEventID is the last event handled for an installation.
func (b *Bot) lastEventID(ctx context.Context, id string) string {
	if cs, ok := b.store.(CursorStore); ok {
		last, err := cs.LastEventID(ctx, id)
		if err == nil {
			return last
		}
		b.opts.logger.WarnContext(ctx, "failed to read the last event id",
			slog.String("installation", id), slog.Any("error", err))
	}
	b.mtx.RLock()
	defer b.mtx.RUnlock()
	return b.cursors[id]
}

// setLastEventID keeps the last event handled for an installation.
func (b *Bot) setLastEventID(ctx context.Context, id, eventID string) {
	b.mtx.Lock()
	b.cursors[id] = eventID
	b.mtx.Unlock()
	if cs, ok := b.store.(CursorStore); ok {
		if err := cs.SetLastEventID(ctx, id, eventID); err != nil {
			b.opts.logger.WarnContext(ctx, "failed to keep the last event id",
				slog.String("installation", id), slog.Any("error", err))
		}
	}
}

// socketURL is the URL of the realtime WebSocket of an API.
func socketURL(apiURL, ticket, lastEventID string) (string, error) {
	u, err := url.Parse(apiURL)
	if err != nil {
		return "", fmt.Errorf("failed to read the API URL: %w", err)
	}
	switch u.Scheme {
	case schemeHTTPS:
		u.Scheme = "wss"
	case schemeHTTP:
		u.Scheme = "ws"
	}
	u.Path = strings.TrimSuffix(u.Path, "/") + "/realtime"
	q := url.Values{"ticket": {ticket}}
	if lastEventID != "" {
		q.Set("last_event_id", lastEventID)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// retryPolicy is the backoff after a socket closed with code, or failed
// with err.
func retryPolicy(code int, err error) [2]time.Duration {
	switch {
	case code == CloseIntegrationsOff, code == CloseTooManySockets,
		errors.Is(err, ErrUnavailable), errors.Is(err, ErrNoRealtime), errors.Is(err, ErrScope):
		return longBackoff
	}
	return shortBackoff
}

// backoff is the delay before an attempt: doubling from the policy's
// first delay up to its longest, give or take 20%.
func backoff(policy [2]time.Duration, attempt int) time.Duration {
	d := policy[0]
	for range min(attempt, 20) {
		d *= 2
		if d >= policy[1] {
			d = policy[1]
			break
		}
	}
	jitter := 0.8 + 0.4*rand.Float64() //nolint:gosec // G404: a jitter, not a secret
	return time.Duration(float64(d) * jitter)
}
