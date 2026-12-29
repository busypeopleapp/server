package call_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/call"
	"busypeople.tech/server/pkg/integration/call/internal/backoff"
	"busypeople.tech/server/pkg/integration/integrationtest"
)

// The requests of a bot that comes back, as a [front] counts them.
const (
	askToken = "POST /oauth/" + integrationtest.WorkspaceSlug + "/token"
	askCalls = "GET /calls/bots"
)

// front is a proxy in front of the fake server, for one installation.
type front struct {
	in integration.Installation

	mtx   sync.Mutex
	asked map[string]int
	// fails are how many of the next requests of each kind fail, and header
	// what the failures answer.
	fails  map[string]int
	header http.Header
}

// newFront puts a proxy between a bot and an installation set up.
func newFront(w *world, installation string) *front {
	w.t.Helper()
	in, err := w.bot.Store().Get(w.t.Context(), installation)
	if err != nil {
		w.t.Fatal(err)
	}
	target, err := url.Parse(w.fake.URL)
	if err != nil {
		w.t.Fatal(err)
	}
	f := &front{asked: map[string]int{}, fails: map[string]int{}, header: http.Header{}}
	proxy := &httputil.ReverseProxy{
		Rewrite:   func(r *httputil.ProxyRequest) { r.SetURL(target) },
		Transport: w.fake.Client().Transport,
		// The bot stopped waiting: nobody reads the answer.
		ErrorHandler: func(rw http.ResponseWriter, _ *http.Request, _ error) { rw.WriteHeader(http.StatusBadGateway) },
	}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if f.failing(rw, r.Method+" "+r.URL.Path) {
			rw.WriteHeader(http.StatusBadGateway)
			_, _ = rw.Write([]byte("<html>Bad Gateway</html>"))
			return
		}
		proxy.ServeHTTP(rw, r)
	}))
	w.t.Cleanup(srv.Close)
	in.APIURL = srv.URL
	in.TokenURL = strings.Replace(in.TokenURL, w.fake.URL, srv.URL, 1)
	f.in = in
	return f
}

// fail makes the next n requests of a kind answer 502; 0 repairs them.
func (f *front) fail(request string, n int) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.fails[request] = n
}

// count is how many requests of a kind came.
func (f *front) count(request string) int {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return f.asked[request]
}

// failing counts a request, and tells whether it fails.
func (f *front) failing(w http.ResponseWriter, request string) bool {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.asked[request]++
	if f.fails[request] == 0 {
		return false
	}
	f.fails[request]--
	maps.Copy(w.Header(), f.header)
	return true
}

// always makes requests fail until told otherwise.
const always = 1 << 30

// joining is the request that joins a call, and leaving the one that leaves it.
func joining(id string) string { return "POST /calls/bots/" + id + "/join" }
func leaving(id string) string { return "POST /calls/bots/" + id + "/leave" }

// setUp adds another installation to the world's bot.
func (w *world) setUp() string {
	w.t.Helper()
	in := w.fake.AddInstallation("Recorder", []string{"calls:read"}, nil)
	w.bot.ServeHTTP(httptest.NewRecorder(),
		httptest.NewRequest(http.MethodGet, w.fake.SetupRedirect("/setup", in.ID), nil))
	return in.ID
}

// restarted is a new process of the bot, which asks for a while.
func (w *world) restarted(opts call.Options, installations ...integration.Installation) *call.Attendant {
	w.t.Helper()
	store := integration.NewMemoryStore()
	for _, in := range installations {
		if err := store.Save(w.t.Context(), in); err != nil {
			w.t.Fatal(err)
		}
	}
	a := call.Attend(w.newBot(store), opts, inCall)
	w.t.Cleanup(a.Close)
	return a
}

// patient are the options of a bot that keeps asking.
func patient() call.Options {
	opts := texts
	opts.ResumeFor = time.Minute
	return opts
}

// quick makes the pauses short.
func quick(ctx context.Context) context.Context {
	return backoff.With(ctx, func(int) time.Duration { return 5 * time.Millisecond })
}

// resuming runs Resume aside.
func resuming(ctx context.Context, a *call.Attendant) <-chan error {
	out := make(chan error, 1)
	go func() { out <- a.Resume(ctx) }()
	return out
}

// answer waits for the end of a Resume.
func answer(t *testing.T, resumed <-chan error) error {
	t.Helper()
	select {
	case err := <-resumed:
		return err
	case <-time.After(20 * time.Second):
		t.Fatal("Resume does not return")
		return nil
	}
}

func TestResumeRetries(t *testing.T) {
	t.Parallel()
	for name, requestOf := range map[string]func(id string) string{
		"token": func(string) string { return askToken },
		"list":  func(string) string { return askCalls },
		"join":  joining,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, func(*world) {})
			id, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
			f, request := newFront(w, w.in.ID), requestOf(id)
			f.fail(request, 2)
			var pauses []int
			ctx := backoff.With(t.Context(), func(failures int) time.Duration {
				pauses = append(pauses, failures)
				return time.Millisecond
			})
			a := w.restarted(patient(), f.in)
			if err := a.Resume(ctx); err != nil {
				t.Fatal(err)
			}
			if f.count(request) != 3 || len(pauses) != 2 || pauses[0] != 0 || pauses[1] != 1 {
				t.Errorf("asked %d times, pauses after %v failures", f.count(request), pauses)
			}
			eventually(t, "the bot in the call", func() bool { return w.media.Connected(id) })
		})
	}
}

func TestResumeOnce(t *testing.T) {
	t.Parallel()
	w := newWorld(t, func(*world) {})
	id, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
	f := newFront(w, w.in.ID)
	f.fail(askCalls, 1)
	ctx := backoff.With(t.Context(), func(int) time.Duration {
		t.Error("a pause")
		return 0
	})
	a := w.restarted(texts, f.in)
	apiErr, ok := errors.AsType[*integration.APIError](a.Resume(ctx))
	if !ok || apiErr.Status != http.StatusBadGateway || f.count(askCalls) != 1 || !w.invited(id) {
		t.Errorf("answered %v, asked %d times", apiErr, f.count(askCalls))
	}
}

func TestResumeOneDown(t *testing.T) {
	t.Parallel()
	w := newWorld(t, func(*world) {})
	other := w.setUp()
	up, down := newFront(w, w.in.ID), newFront(w, other)
	in, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
	late, _ := w.fake.InviteToCall(other, w.alice, nil)
	down.fail(askCalls, always)
	a := w.restarted(patient(), up.in, down.in)
	resumed := resuming(quick(t.Context()), a)

	eventually(t, "the bot in the first call", func() bool { return w.media.Connected(in) })
	eventually(t, "the other asked again", func() bool { return down.count(askCalls) > 5 })
	down.fail(askCalls, 0)
	if err := answer(t, resumed); err != nil {
		t.Error(err)
	}
	eventually(t, "the bot in the second call", func() bool { return w.media.Connected(late) })
	if up.count(askToken) != 1 || up.count(askCalls) != 1 || up.count(joining(in)) != 1 {
		t.Errorf("the first was asked again: %v", up.asked)
	}
}

func TestResumeRemovedInstallation(t *testing.T) {
	t.Parallel()
	w := newWorld(t, func(*world) {})
	removed, down := newFront(w, w.setUp()), newFront(w, w.in.ID)
	removed.in.ClientSecret = "changed since"
	id, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
	down.fail(askToken, 2)
	a := w.restarted(patient(), removed.in, down.in)
	err := a.Resume(quick(t.Context()))
	if !errors.Is(err, integration.ErrInvalidClient) || !strings.Contains(err.Error(), removed.in.ID) ||
		strings.Contains(err.Error(), down.in.ID) {
		t.Errorf("answered %v", err)
	}
	if removed.count(askToken) != 1 || down.count(askToken) != 3 {
		t.Errorf("asked %d and %d times", removed.count(askToken), down.count(askToken))
	}
	eventually(t, "the bot in the call", func() bool { return w.media.Connected(id) })
}

func TestResumeDoesNotTakeBack(t *testing.T) {
	t.Parallel()
	for name, lose := range map[string]func(w *world, f *front, c *call.Call){
		"taken by another process": func(w *world, _ *front, c *call.Call) {
			other, err := call.Join(w.t.Context(), w.client(), c.ID(), texts)
			if err != nil {
				w.t.Fatal(err)
			}
			w.t.Cleanup(other.Close)
			if err = c.Wait(); !errors.Is(err, call.ErrReplaced) {
				w.t.Errorf("ended with %v", err)
			}
		},
		// The server does not know: it still lists the call.
		"left": func(w *world, f *front, c *call.Call) {
			f.fail(leaving(c.ID()), always)
			if err := c.Leave(w.t.Context()); err == nil {
				w.t.Error("left for good")
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, func(*world) {})
			f := newFront(w, w.in.ID)
			lost, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
			failing, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
			f.fail(joining(failing), always)
			a := w.restarted(patient(), f.in)
			resumed := resuming(quick(t.Context()), a)
			eventually(t, "the bot in the call", func() bool { return len(a.Calls()) == 1 })
			lose(w, f, a.Calls()[0])
			eventually(t, "the call over", func() bool { return len(a.Calls()) == 0 })

			tries := f.count(askCalls)
			eventually(t, "more tries", func() bool { return f.count(askCalls) > tries+5 })
			f.fail(joining(failing), 0)
			if err := answer(t, resumed); err != nil {
				t.Error(err)
			}
			eventually(t, "the bot in the other call", func() bool { return w.media.Connected(failing) })
			if n := f.count(joining(lost)); n != 1 || len(a.Calls()) != 1 {
				t.Errorf("the call lost was joined %d times, in %d calls", n, len(a.Calls()))
			}
		})
	}
}

func TestResumeLastingCallError(t *testing.T) {
	t.Parallel()
	w := newWorld(t, func(*world) {})
	f := newFront(w, w.in.ID)
	refusing, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
	passing, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
	errBroken, errDown := errors.New("no settings"), errors.New("the settings are down")
	asked := map[string]int{}
	opts := accepting(func(_ context.Context, _ *integration.Client, info integration.CallInfo) (call.Decision, error) {
		asked[info.ID]++
		switch {
		case info.ID == refusing:
			return call.Decision{}, errBroken
		case asked[passing] < 3:
			return call.Decision{}, errors.Join(errDown, integration.ErrRetry)
		}
		return call.Decision{Join: true}, nil
	})
	opts.ResumeFor = time.Minute
	err := w.restarted(opts, f.in).Resume(quick(t.Context()))
	if !errors.Is(err, errBroken) || errors.Is(err, errDown) {
		t.Errorf("answered %v", err)
	}
	if asked[refusing] != 1 || asked[passing] != 3 {
		t.Errorf("asked %d and %d times", asked[refusing], asked[passing])
	}
}

func TestResumeStops(t *testing.T) {
	t.Parallel()
	for name, stop := range map[string]func(ctx context.Context, cancel func(), a *call.Attendant) error{
		"ctx":   func(_ context.Context, cancel func(), _ *call.Attendant) error { cancel(); return nil },
		"Close": func(_ context.Context, _ func(), a *call.Attendant) error { a.Close(); return nil },
		"Leave": func(ctx context.Context, _ func(), a *call.Attendant) error { return a.Leave(ctx) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, func(*world) {})
			f := newFront(w, w.in.ID)
			f.fail(askCalls, always)
			paused := make(chan struct{})
			ctx, cancel := context.WithCancel(backoff.With(t.Context(), func(int) time.Duration {
				close(paused)
				return time.Hour
			}))
			defer cancel()
			opts := patient()
			opts.ResumeFor = 2 * time.Hour
			a := w.restarted(opts, f.in)
			resumed := resuming(ctx, a)
			<-paused
			start := time.Now()
			if err := stop(t.Context(), cancel, a); err != nil {
				t.Error(err)
			}
			err := answer(t, resumed)
			if took := time.Since(start); took > 5*time.Second {
				t.Errorf("stopped after %s", took)
			}
			// Why it stopped, and what failed before.
			if apiErr, ok := errors.AsType[*integration.APIError](err); !ok || apiErr.Status != http.StatusBadGateway {
				t.Errorf("answered %v", err)
			}
			if name == "ctx" && !errors.Is(err, context.Canceled) {
				t.Errorf("answered %v", err)
			}
			if f.count(askCalls) != 1 {
				t.Errorf("asked %d times", f.count(askCalls))
			}
		})
	}
}

func TestResumeGivesUp(t *testing.T) {
	t.Parallel()
	w := newWorld(t, func(*world) {})
	f := newFront(w, w.in.ID)
	f.fail(askCalls, always)
	opts := patient()
	opts.ResumeFor = 300 * time.Millisecond
	start := time.Now()
	// The pause is cut to try a last time.
	err := w.restarted(opts, f.in).Resume(backoff.With(t.Context(), func(int) time.Duration { return time.Hour }))
	if apiErr, ok := errors.AsType[*integration.APIError](err); !ok || apiErr.Status != http.StatusBadGateway {
		t.Errorf("answered %v", err)
	}
	if took := time.Since(start); took < opts.ResumeFor || f.count(askCalls) != 2 {
		t.Errorf("gave up after %s, asked %d times", took, f.count(askCalls))
	}
}

func TestResumeRetryAfter(t *testing.T) {
	t.Parallel()
	for name, request := range map[string]string{"token": askToken, "API": askCalls} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, func(*world) {})
			f := newFront(w, w.in.ID)
			f.fail(request, 1)
			f.header.Set("Retry-After", "1")
			start := time.Now()
			if err := w.restarted(patient(), f.in).Resume(quick(t.Context())); err != nil {
				t.Fatal(err)
			}
			if took := time.Since(start); took < time.Second || f.count(request) != 2 {
				t.Errorf("asked %d times in %s", f.count(request), took)
			}
			// Longer than the bot asks for: it does not wait.
			f = newFront(w, w.in.ID)
			f.fail(request, always)
			f.header.Set("Retry-After", "3600")
			if err := w.restarted(patient(), f.in).Resume(quick(t.Context())); err == nil || f.count(request) != 1 {
				t.Errorf("answered %v, asked %d times", err, f.count(request))
			}
		})
	}
}

func TestResumeLogs(t *testing.T) {
	t.Parallel()
	w := newWorld(t, func(*world) {})
	f := newFront(w, w.in.ID)
	f.fail(askToken, 1)
	closed := f.in // Nothing listens there any more.
	closed.ID = integrationtest.NewID()
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	closed.TokenURL = srv.URL + "/oauth/" + integrationtest.WorkspaceSlug + "/token"
	store := integration.NewMemoryStore()
	for _, in := range []integration.Installation{f.in, closed} {
		if err := store.Save(t.Context(), in); err != nil {
			t.Fatal(err)
		}
	}
	var logs bytes.Buffer // Its handler writes one line at a time.
	bot := integration.New(integration.Manifest{Name: "Recorder", Delivery: integration.WebSocket}, store,
		integration.WithLogger(slog.New(slog.NewTextHandler(&logs, nil))))
	opts := patient()
	opts.ResumeFor = 200 * time.Millisecond
	a := call.Attend(bot, opts, inCall)
	t.Cleanup(a.Close)
	if err := a.Resume(quick(t.Context())); err == nil {
		t.Error("answered no error")
	}
	for _, want := range []string{f.in.ID, closed.ID, "502", "connection refused", "trying again", "giving up"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("no %q in the logs", want)
		}
	}
	for _, secret := range []string{f.in.ClientSecret, f.in.SigningSecret, integrationtest.WorkspaceSlug} {
		if strings.Contains(logs.String(), secret) {
			t.Errorf("%q in the logs", secret)
		}
	}
	if t.Failed() {
		t.Log(logs.String())
	}
}

// gap streams a bot whose last event the server no longer stores.
func (w *world) gap(ctx context.Context, opts call.Options, in integration.Installation) *call.Attendant {
	w.t.Helper()
	store := integration.NewMemoryStore()
	if err := errors.Join(store.Save(ctx, in), store.SetLastEventID(ctx, in.ID, integrationtest.NewID())); err != nil {
		w.t.Fatal(err)
	}
	bot := w.newBot(store)
	a := call.Attend(bot, opts, inCall)
	ctx, cancel := context.WithCancel(ctx)
	streamed := make(chan struct{})
	go func() {
		defer close(streamed)
		_ = bot.Stream(ctx)
	}()
	w.t.Cleanup(func() {
		a.Close()
		cancel()
		<-streamed
	})
	return a
}

func TestGapRetries(t *testing.T) {
	t.Parallel()
	w := newWorld(t, func(*world) {})
	f := newFront(w, w.in.ID)
	missed, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
	f.fail(askCalls, always)
	w.gap(quick(t.Context()), patient(), f.in)
	eventually(t, "more tries", func() bool { return f.count(askCalls) > 5 })
	// The events go on meanwhile.
	next, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
	eventually(t, "the bot in the next call", func() bool { return w.media.Connected(next) })
	if w.media.Connected(missed) {
		t.Error("in the call missed")
	}
	f.fail(askCalls, 0)
	eventually(t, "the bot in the call missed", func() bool { return w.media.Connected(missed) })
	if n := f.count(joining(next)); n != 1 {
		t.Errorf("joined %d times", n)
	}
}

func TestGapOnce(t *testing.T) {
	t.Parallel()
	w := newWorld(t, func(*world) {})
	f := newFront(w, w.in.ID)
	missed, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
	f.fail(askCalls, 1)
	w.gap(quick(t.Context()), texts, f.in)
	eventually(t, "a try", func() bool { return f.count(askCalls) == 1 })
	next, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
	eventually(t, "the bot in the next call", func() bool { return w.media.Connected(next) })
	if f.count(askCalls) != 1 || !w.invited(missed) {
		t.Errorf("asked %d times", f.count(askCalls))
	}
}

func TestGapStops(t *testing.T) {
	t.Parallel()
	w := newWorld(t, func(*world) {})
	f := newFront(w, w.in.ID)
	f.fail(askCalls, always)
	a := w.gap(quick(t.Context()), patient(), f.in)
	eventually(t, "more tries", func() bool { return f.count(askCalls) > 5 })
	a.Close()
	time.Sleep(100 * time.Millisecond) // The request going on, if any.
	tries := f.count(askCalls)
	time.Sleep(100 * time.Millisecond)
	if n := f.count(askCalls); n != tries {
		t.Errorf("asked %d more times", n-tries)
	}
}

func TestGapDoesNotTakeBack(t *testing.T) {
	t.Parallel()
	w := newWorld(t, func(*world) {})
	f := newFront(w, w.in.ID)
	store := &forgetful{MemoryStore: integration.NewMemoryStore()}
	if err := store.Save(t.Context(), f.in); err != nil {
		t.Fatal(err)
	}
	bot := w.newBot(store)
	a := call.Attend(bot, patient(), inCall)
	t.Cleanup(a.Close)
	taken, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
	if err := a.Resume(t.Context()); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the bot in the call", func() bool { return w.media.Connected(taken) })
	other, err := call.Join(t.Context(), w.client(), taken, texts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(other.Close)
	eventually(t, "the call taken", func() bool { return len(a.Calls()) == 0 })

	missed, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
	w.stream(bot) // Starts with a gap.
	eventually(t, "the bot in the call missed", func() bool { return w.media.Connected(missed) })
	if n := f.count(joining(taken)); n != 1 || other.Err() != nil {
		t.Errorf("joined %d times, the other process ended with %v", n, other.Err())
	}
	// A new Resume is asked for: it takes the call back.
	if err = a.Resume(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := f.count(joining(taken)); n != 2 {
		t.Errorf("joined %d times", n)
	}
}

// forgetful is a store whose last event is one the server no longer has.
type forgetful struct {
	*integration.MemoryStore
}

func (*forgetful) LastEventID(context.Context, string) (string, error) {
	return integrationtest.NewID(), nil
}
