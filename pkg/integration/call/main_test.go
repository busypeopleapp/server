package call_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/call"
	"busypeople.tech/server/pkg/integration/integrationtest"
	"busypeople.tech/server/pkg/integration/integrationtest/calltest"
)

// texts are the options of the tests' bot.
var texts = call.Options{
	Reason:     map[string]string{"en_US": "I record this call."},
	PrivacyURL: map[string]string{"en_US": "https://bot.example.com/privacy"},
}

// world is a workspace with a bot, streaming its events, and the media
// server of its calls.
type world struct {
	t     *testing.T
	fake  *integrationtest.Server
	media *calltest.Server
	bot   *integration.Bot
	in    integrationtest.Installation
	alice string
	bob   string

	mtx    sync.Mutex
	errors []error
}

// newWorld makes a world; setUp registers the bot's handlers before it
// streams.
func newWorld(t *testing.T, setUp func(w *world)) *world {
	t.Helper()
	w := &world{t: t, fake: integrationtest.NewServer()}
	t.Cleanup(w.fake.Close)
	w.media = calltest.NewServer(w.fake)
	t.Cleanup(w.media.Shutdown)
	w.alice, w.bob = w.fake.AddMember("Alice", "Martin"), w.fake.AddMember("Bob", "Stone")
	w.in = w.fake.AddInstallation("Recorder", []string{"calls:read", "chats:write", "pages:write"}, nil)

	w.bot = w.newBot(integration.NewMemoryStore())
	u, err := url.Parse(w.fake.SetupRedirect("/setup", w.in.ID))
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	w.bot.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, u.String(), nil))
	if rec.Code != http.StatusFound {
		t.Fatalf("setup answered %d", rec.Code)
	}
	setUp(w)
	w.stream(w.bot)
	return w
}

// newBot makes a bot over a store.
func (w *world) newBot(store integration.Store) *integration.Bot {
	return integration.New(integration.Manifest{
		Name: "Recorder", Scopes: []integration.Scope{integration.CallsRead}, Delivery: integration.WebSocket,
	}, store, integration.WithHTTPClient(w.fake.Client()), integration.WithLogger(slog.New(slog.DiscardHandler)),
		integration.WithErrorHandler(func(_ context.Context, _ *integration.Event, err error) {
			w.mtx.Lock()
			defer w.mtx.Unlock()
			w.errors = append(w.errors, err)
		}))
}

// stream streams a bot's events until the test ends.
func (w *world) stream(bot *integration.Bot) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = bot.Stream(ctx)
	}()
	w.t.Cleanup(func() {
		cancel()
		<-done
	})
	eventually(w.t, "the event stream", func() bool { return w.fake.Sockets(w.in.ID) > 0 })
}

// client is the bot's client.
func (w *world) client() *integration.Client {
	w.t.Helper()
	c, err := w.bot.Client(w.t.Context(), w.in.ID)
	if err != nil {
		w.t.Fatal(err)
	}
	return c
}

// failed tells a handler failed with an error.
func (w *world) failed(target error) bool {
	w.mtx.Lock()
	defer w.mtx.Unlock()
	for _, err := range w.errors {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}

// heard is what the speakers of a call said: the frames of each, by name
// and device.
type heard struct {
	mtx    sync.Mutex
	frames map[string][]call.Frame
	guests map[string]bool
}

// listen collects a call until it is over.
func (h *heard) listen(c *call.Call) {
	var wg sync.WaitGroup
	for s := range c.Speakers() {
		wg.Go(func() {
			key := s.Name + "/" + s.Device
			h.mtx.Lock()
			h.guests[key] = s.External
			h.mtx.Unlock()
			for f := range s.Frames() {
				h.mtx.Lock()
				h.frames[key] = append(h.frames[key], f)
				h.mtx.Unlock()
			}
		})
	}
	wg.Wait()
}

// words are the packets heard from someone, silence left out.
func (h *heard) words(key string) []byte {
	h.mtx.Lock()
	defer h.mtx.Unlock()
	var out []byte
	for _, f := range h.frames[key] {
		if !f.Silence {
			out = append(out, f.Opus[1])
		}
	}
	return out
}

// newHeard hears nothing yet.
func newHeard() *heard {
	return &heard{frames: map[string][]call.Frame{}, guests: map[string]bool{}}
}

// say is an Opus packet of 20 ms told apart by a byte.
func say(n byte) []byte {
	return []byte{0xf8, n}
}

// talk makes a voice say the same thing, until the function it gives is
// called.
func talk(v *calltest.Voice, n byte) func() {
	quit, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-quit:
				return
			default:
				v.Play(say(n))
			}
		}
	}()
	return func() {
		close(quit)
		<-done
	}
}

// eventually waits for cond, failing the test after 20 s.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
