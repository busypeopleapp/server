package integration

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
)

// HandlerFunc handles an event. Its error goes to the error handler
// ([WithErrorHandler]).
type HandlerFunc func(ctx context.Context, e *Event) error

// Bot is an integration: it serves its manifest, its setup and
// settings pages and its webhook (an [http.Handler]), keeps its installations in a [Store],
// receives their events by webhook or over the WebSocket ([Bot.Stream])
// and dispatches them to its handlers. Register the handlers before
// serving.
type Bot struct {
	manifest Manifest
	store    Store
	opts     *options
	// prefix is the path of the manifest's BaseURL.
	prefix string
	mux    *http.ServeMux
	// webhookSlots bounds the webhook events handled at once.
	webhookSlots chan struct{}

	mtx      sync.RWMutex
	handlers map[EventType][]HandlerFunc
	gaps     []func(context.Context, *Gap) error
	clients  map[string]*Client
	cursors  map[string]string
	stream   *streamer
	// formRuns are the submissions being handled ([Bot.OnForm]).
	formRuns map[string]*formRun
}

// New creates an integration from its manifest, keeping its
// installations in store.
func New(m Manifest, store Store, opts ...Option) *Bot {
	o := newOptions(opts)
	b := &Bot{
		manifest:     m,
		store:        store,
		opts:         o,
		webhookSlots: make(chan struct{}, o.concurrency),
		handlers:     make(map[EventType][]HandlerFunc),
		clients:      map[string]*Client{},
		cursors:      map[string]string{},
		formRuns:     map[string]*formRun{},
		mux:          http.NewServeMux(),
	}
	if u, err := url.Parse(m.BaseURL); err == nil {
		b.prefix = strings.TrimSuffix(u.Path, "/")
	}
	b.mux.HandleFunc(b.prefix+ManifestPath, b.serveManifest)
	b.mux.HandleFunc(b.prefix+SetupPath, b.serveSetup)
	if o.onSettings != nil {
		b.mux.HandleFunc(b.prefix+SettingsPath, b.serveSettings)
	}
	if m.Delivery == Webhook {
		b.mux.HandleFunc(b.prefix+EventsPath, b.serveEvents)
	}
	return b
}

// ServeHTTP serves the manifest ([ManifestPath]), the setup page
// ([SetupPath]), the settings page ([SettingsPath], with [WithSettings]) and, with [Webhook] delivery, the webhook
// ([EventsPath]), under the path of the manifest's BaseURL.
func (b *Bot) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b.mux.ServeHTTP(w, r)
}

// ManifestHandler serves the manifest, wherever it is mounted.
func (b *Bot) ManifestHandler() http.Handler {
	return http.HandlerFunc(b.serveManifest)
}

// SetupHandler serves the setup page, wherever it is mounted: it
// exchanges the setup code for the installation's credentials, saves
// them, then sends the admin back to the workspace.
func (b *Bot) SetupHandler() http.Handler {
	return http.HandlerFunc(b.serveSetup)
}

// SettingsHandler serves the settings page, wherever it is mounted: it
// exchanges the settings code for the admin who opened it, then calls the
// function of [WithSettings]; 404 without one.
func (b *Bot) SettingsHandler() http.Handler {
	return http.HandlerFunc(b.serveSettings)
}

// WebhookHandler serves the webhook, wherever it is mounted: it checks
// the signature and the timestamp, handles the event (unless already
// handled), then answers: 200, or 503 when a handler asked for it again
// ([ErrRetry]). The server waits 10 s for the answer: past it, it
// delivers the event again.
func (b *Bot) WebhookHandler() http.Handler {
	return http.HandlerFunc(b.serveEvents)
}

// Store is the bot's store of installations.
func (b *Bot) Store() Store {
	return b.store
}

// Client is the REST client of an installation of the store:
// [ErrNoInstallation] when there is none.
func (b *Bot) Client(ctx context.Context, installation string) (*Client, error) {
	b.mtx.RLock()
	c := b.clients[installation]
	b.mtx.RUnlock()
	if c != nil {
		return c, nil
	}
	in, err := b.store.Get(ctx, installation)
	if err != nil {
		return nil, fmt.Errorf("failed to read installation %s: %w", installation, err)
	}
	b.mtx.Lock()
	defer b.mtx.Unlock()
	if c = b.clients[installation]; c == nil {
		c = newClient(in, b.opts)
		b.clients[installation] = c
	}
	return c, nil
}

// On adds a handler of the events of a type, raw: for the types the SDK
// has no typed handler for. A type the SDK knows is added to the
// manifest's events; list a newer one in [Manifest.Events] (the server
// refuses a manifest naming an event it does not know).
func (b *Bot) On(t EventType, fn HandlerFunc) {
	b.mtx.Lock()
	defer b.mtx.Unlock()
	b.handlers[t] = append(b.handlers[t], fn)
}

// OnGap adds a handler of the gaps of the WebSocket: the last event id
// the stream had is no longer stored on the server (older than its 7
// days of retention), so events may be missing. Read the state through
// the API; live events follow.
func (b *Bot) OnGap(fn func(ctx context.Context, g *Gap) error) {
	b.mtx.Lock()
	defer b.mtx.Unlock()
	b.gaps = append(b.gaps, fn)
}

// handledEvents are the types with a handler the manifest lists: those
// the SDK knows, but the installation events, which every integration
// gets.
func (b *Bot) handledEvents() []EventType {
	b.mtx.RLock()
	defer b.mtx.RUnlock()
	var out []EventType
	for t := range b.handlers {
		if slices.Contains(knownEvents, t) && t != EventInstallationUpdated && t != EventInstallationDeleted {
			out = append(out, t)
		}
	}
	slices.Sort(out)
	return out
}

// handle handles an event: its handlers, then what the SDK does itself
// (an installation updated or deleted). It tells whether to handle it
// again later: its client could not be made, or a handler asked for it
// ([ErrRetry]).
func (b *Bot) handle(ctx context.Context, e *Event) bool {
	c, err := b.Client(ctx, e.Integration)
	if err != nil {
		b.opts.onError(ctx, e, err)
		return true
	}
	e.client = c
	b.mtx.RLock()
	handlers := slices.Clone(b.handlers[e.Type])
	b.mtx.RUnlock()
	retry := false
	for _, h := range handlers {
		if err = h(ctx, e); err != nil {
			b.opts.onError(ctx, e, err)
			retry = retry || errors.Is(err, ErrRetry)
		}
	}
	if retry {
		return true
	}
	if e.Type == EventInstallationUpdated {
		b.updateInstallation(ctx, e)
	}
	if e.Type == EventInstallationDeleted {
		b.removeInstallation(ctx, e.Integration)
	}
	return false
}

// updateInstallation keeps the scopes and events an installation now
// holds.
func (b *Bot) updateInstallation(ctx context.Context, e *Event) {
	var o InstallationObject
	if err := e.Decode(&o); err != nil {
		b.opts.onError(ctx, e, err)
		return
	}
	in, err := b.store.Get(ctx, e.Integration)
	if err == nil {
		in.Scopes, in.Events = o.Scopes, o.Events
		err = b.store.Save(ctx, in)
	}
	if err != nil && !errors.Is(err, ErrNoInstallation) {
		b.opts.onError(ctx, e, fmt.Errorf("failed to update the installation: %w", err))
	}
}

// removeInstallation forgets an installation removed from its
// workspace.
func (b *Bot) removeInstallation(ctx context.Context, id string) {
	if err := b.store.Delete(ctx, id); err != nil {
		b.opts.logger.ErrorContext(ctx, "failed to delete an installation",
			slog.String("installation", id), slog.Any("error", err))
	}
	b.mtx.Lock()
	delete(b.clients, id)
	delete(b.cursors, id)
	b.mtx.Unlock()
}

// installed takes an installation set up: a new client, and a socket
// when streaming.
func (b *Bot) installed(in Installation) {
	b.mtx.Lock()
	b.clients[in.ID] = newClient(in, b.opts)
	s := b.stream
	b.mtx.Unlock()
	if s != nil {
		s.start(in.ID)
	}
}

// on adds a typed handler: decode reads the typed event.
func on[T any](b *Bot, t EventType, decode func(*Event) (*T, error), fn func(context.Context, *T) error) {
	b.On(t, func(ctx context.Context, e *Event) error {
		v, err := decode(e)
		if err != nil {
			return err
		}
		return fn(ctx, v)
	})
}
