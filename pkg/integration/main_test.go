package integration_test

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/integrationtest"
)

// quiet is a logger writing nothing.
var quiet = slog.New(slog.DiscardHandler)

// botServer serves a bot made once its URL is known.
type botServer struct {
	*httptest.Server

	bot *integration.Bot
}

// newBot starts a bot talking to the fake server, at an httptest URL.
func newBot(
	t *testing.T,
	fake *integrationtest.Server,
	m integration.Manifest,
	store integration.Store,
	opts ...integration.Option,
) *botServer {
	t.Helper()
	bs := &botServer{}
	bs.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bs.bot.ServeHTTP(w, r)
	}))
	t.Cleanup(bs.Close)
	m.BaseURL = bs.URL
	opts = append([]integration.Option{integration.WithHTTPClient(fake.Client()), integration.WithLogger(quiet)},
		opts...)
	bs.bot = integration.New(m, store, opts...)
	return bs
}

// setUp runs the setup of an installation through the bot's setup page,
// as the admin's browser does; it answers where the browser was sent.
func (bs *botServer) setUp(t *testing.T, fake *integrationtest.Server, installation string) *http.Response {
	t.Helper()
	return follow(t, fake.SetupRedirect(bs.URL+integration.SetupPath, installation))
}

// follow opens a setup redirect, as the admin's browser does, without
// following the redirect back to the workspace.
func follow(t *testing.T, redirect string) *http.Response {
	t.Helper()
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, redirect, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp
}

// exchange runs a setup exchange without a bot: the credentials.
func exchange(t *testing.T, fake *integrationtest.Server, installation string) integration.Installation {
	t.Helper()
	u, err := url.Parse(fake.SetupRedirect("https://bot.example.com/setup", installation))
	if err != nil {
		t.Fatal(err)
	}
	in, err := integration.Exchange(t.Context(), fake.Client(), fake.URL, u.Query().Get("code"))
	if err != nil {
		t.Fatal(err)
	}
	return in
}

// eventually waits for cond, failing the test after 10 s.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
