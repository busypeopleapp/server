package integration_test

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/integrationtest"
)

// settingsWorld is a bot with settings, set up on a fake server.
type settingsWorld struct {
	fake  *integrationtest.Server
	bs    *botServer
	store integration.Store
	in    integrationtest.Installation
	alice string
	// opened gets the admins who opened the settings.
	opened chan integration.Settings
	logs   *bytes.Buffer
}

func newSettingsWorld(t *testing.T) *settingsWorld {
	t.Helper()
	w := &settingsWorld{
		fake: integrationtest.NewServer(), store: integration.NewMemoryStore(),
		opened: make(chan integration.Settings, 10), logs: &bytes.Buffer{},
	}
	t.Cleanup(w.fake.Close)
	w.bs = newBot(t, w.fake, integration.Manifest{Name: "Bot", Scopes: []integration.Scope{integration.ChatsRead}},
		w.store, integration.WithLogger(slog.New(slog.NewTextHandler(w.logs, nil))),
		integration.WithSettings(func(rw http.ResponseWriter, r *http.Request, s integration.Settings) {
			w.opened <- s
			http.SetCookie(rw, &http.Cookie{Name: "session", Value: s.Admin.UserID, HttpOnly: true, Secure: true})
			http.Redirect(rw, r, "/preferences", http.StatusSeeOther)
		}))
	w.in = w.fake.AddInstallation("Bot", []string{"chats:read"}, nil)
	if resp := w.bs.setUp(t, w.fake, w.in.ID); resp.StatusCode != http.StatusFound {
		t.Fatalf("setup answered %d", resp.StatusCode)
	}
	w.alice = w.fake.AddMember("Alice", "Martin")
	return w
}

// redirect is where BusyPeople sends Alice's browser.
func (w *settingsWorld) redirect() string {
	return w.fake.SettingsRedirect(w.bs.URL+integration.SettingsPath, w.in.ID, w.alice)
}

// open opens a settings page: its status, headers and body.
func (w *settingsWorld) open(t *testing.T, page string) (*http.Response, string) {
	t.Helper()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Get(page)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Errorf("the page's headers are %v", resp.Header)
	}
	return resp, string(body)
}

func TestSettings(t *testing.T) {
	w := newSettingsWorld(t)
	w.fake.SetMemberLocale(w.alice, "fr_FR")
	w.fake.SetMemberTimeZone(w.alice, "Europe/Paris")
	before, tokens := w.fake.Credentials(w.in.ID), w.fake.TokenRequests()

	redirect := w.redirect()
	resp, _ := w.open(t, redirect)
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/preferences" ||
		len(resp.Cookies()) != 1 {
		t.Fatalf("the settings answered %d, %v", resp.StatusCode, resp.Header)
	}
	s := <-w.opened
	if want := (integration.SettingsAdmin{
		UserID: w.alice, Name: "Alice Martin", EffectiveLocale: "fr_FR", EffectiveTimeZone: "Europe/Paris",
	}); s.Admin != want {
		t.Errorf("the admin is %+v", s.Admin)
	}
	if s.Installation.ID != w.in.ID || s.ReturnURL != w.fake.URL+"/workspace/integrations/"+w.in.ID {
		t.Errorf("opened %+v", s)
	}
	if after := w.fake.Credentials(w.in.ID); after.ClientSecret != before.ClientSecret ||
		after.SigningSecret != before.SigningSecret || w.fake.TokenRequests() > tokens+1 {
		t.Error("the credentials changed")
	}

	// The code works once.
	resp, body := w.open(t, redirect)
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(body, "Open the settings again from BusyPeople") {
		t.Errorf("a used code answered %d: %s", resp.StatusCode, body)
	}
	u, _ := url.Parse(redirect)
	if code := u.Query().Get("code"); code == "" || strings.Contains(w.logs.String(), code) {
		t.Error("the code is logged")
	}
}

func TestSettingsRefusals(t *testing.T) {
	w := newSettingsWorld(t)
	with := func(page, param, value string) string {
		u, err := url.Parse(page)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		q.Set(param, value)
		u.RawQuery = q.Encode()
		return u.String()
	}
	expired := w.redirect()
	w.fake.ExpireSettings()
	setup, _ := url.Parse(w.fake.SetupRedirect("https://bot.example.com/setup", w.in.ID))
	for name, tc := range map[string]struct {
		page   string
		status int
	}{
		"expired":                 {expired, http.StatusBadRequest},
		"no code":                 {with(w.redirect(), "code", ""), http.StatusBadRequest},
		"unknown code":            {with(w.redirect(), "code", "nope"), http.StatusBadRequest},
		"a setup code":            {with(w.redirect(), "code", setup.Query().Get("code")), http.StatusBadRequest},
		"another API":             {with(w.redirect(), "api_url", "https://evil.example.com"), http.StatusBadRequest},
		"an unknown installation": {with(w.redirect(), "installation", "nope"), http.StatusNotFound},
		"no installation":         {with(w.redirect(), "installation", ""), http.StatusBadRequest},
	} {
		if resp, _ := w.open(t, tc.page); resp.StatusCode != tc.status {
			t.Errorf("%s: answered %d, want %d", name, resp.StatusCode, tc.status)
		}
	}

	// No longer an admin.
	page := w.redirect()
	w.fake.RevokeAdmin(w.alice)
	if resp, _ := w.open(t, page); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("a former admin got %d", resp.StatusCode)
	}

	// The return URL is the server's, not the query's.
	if len(w.opened) != 0 {
		t.Fatal("a refused request reached the integration")
	}
	_, _ = w.open(t, with(w.redirect(), "return_url", "https://evil.example.com"))
	if s := <-w.opened; !strings.HasPrefix(s.ReturnURL, w.fake.URL+"/") {
		t.Errorf("the return URL is %q", s.ReturnURL)
	}

	resp, err := http.Post(w.redirect(), "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("a POST answered %d", resp.StatusCode)
	}

	w.fake.SetOff(true)
	if off, body := w.open(t, w.redirect()); off.StatusCode != http.StatusBadGateway ||
		!strings.Contains(body, "integrations are off") {
		t.Errorf("while off, answered %d: %s", off.StatusCode, body)
	}
}

func TestExchangeSettings(t *testing.T) {
	w := newSettingsWorld(t)
	c, err := w.bs.bot.Client(t.Context(), w.in.ID)
	if err != nil {
		t.Fatal(err)
	}
	other, _ := newClient(t, w.fake, []string{"tasks:read"})
	u, _ := url.Parse(w.redirect())
	code := u.Query().Get("code")

	// Another installation cannot use it, nor use it up.
	if _, err = other.ExchangeSettings(t.Context(), code); !errors.Is(err, integration.ErrInvalidSettingsCode) {
		t.Fatalf("another installation got %v", err)
	}

	// Two exchanges at once: one gets the admin.
	var wg sync.WaitGroup
	results := make(chan error, 8)
	for range cap(results) {
		wg.Go(func() {
			_, exchangeErr := c.ExchangeSettings(t.Context(), code)
			results <- exchangeErr
		})
	}
	wg.Wait()
	close(results)
	won := 0
	for err = range results {
		switch {
		case err == nil:
			won++
		case !errors.Is(err, integration.ErrInvalidSettingsCode):
			t.Error(err)
		}
	}
	if won != 1 {
		t.Errorf("%d exchanges got the admin", won)
	}

	// A settings code does not set an installation up.
	u, _ = url.Parse(w.redirect())
	if _, err = integration.Exchange(t.Context(), w.fake.Client(), w.fake.URL, u.Query().Get("code")); err == nil {
		t.Error("a settings code set the installation up")
	}
}

func TestNoSettings(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	bs := newBot(t, fake, integration.Manifest{Name: "Bot"}, integration.NewMemoryStore())
	if resp := follow(t, bs.URL+integration.SettingsPath); resp.StatusCode != http.StatusNotFound {
		t.Errorf("answered %d", resp.StatusCode)
	}
	read := func(bs *botServer) string {
		resp, err := http.Get(bs.URL + integration.ManifestPath)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	if strings.Contains(read(bs), "settings_url") {
		t.Error("the manifest has a settings_url")
	}
	w := newSettingsWorld(t)
	if !strings.Contains(read(w.bs), `"settings_url":"`+w.bs.URL+`/settings"`) {
		t.Error("the manifest has no settings_url")
	}
}
