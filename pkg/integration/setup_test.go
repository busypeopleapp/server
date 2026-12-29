package integration_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/integrationtest"
)

func TestSetupRefusals(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	store := integration.NewMemoryStore()
	installed := 0
	bs := newBot(t, fake, integration.Manifest{Name: "Bot", Scopes: []integration.Scope{integration.ChatsRead}},
		store, integration.WithOnInstall(func(context.Context, integration.Installation) error {
			installed++
			return nil
		}))
	in := fake.AddInstallation("Bot", []string{"chats:read"}, nil)

	// No code, an http API elsewhere than on loopback, a used code.
	for name, query := range map[string]string{
		"no code":  "?api_url=" + fake.URL,
		"http API": "?code=x&api_url=http://api.example.com",
	} {
		if resp := follow(t, bs.URL+integration.SetupPath+query); resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s: setup answered %d", name, resp.StatusCode)
		}
	}
	redirect := fake.SetupRedirect(bs.URL+integration.SetupPath, in.ID)
	if resp := follow(t, redirect); resp.StatusCode != http.StatusFound {
		t.Fatalf("setup answered %d", resp.StatusCode)
	}
	if resp := follow(t, redirect); resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("a used code answered %d", resp.StatusCode)
	}
	if installed != 1 {
		t.Fatalf("OnInstall called %d times", installed)
	}

	// The same installation id from another server: refused.
	known, _ := store.Get(t.Context(), in.ID)
	known.APIURL = "https://other.example.com"
	_ = store.Save(t.Context(), known)
	if resp := bs.setUp(t, fake, in.ID); resp.StatusCode != http.StatusConflict {
		t.Fatalf("another server's installation answered %d", resp.StatusCode)
	}

	// Integrations off: the exchange is refused.
	fake.SetOff(true)
	if _, err := integration.Exchange(t.Context(), fake.Client(), fake.URL, "unknown"); !errors.Is(
		err, integration.ErrUnavailable) {
		t.Fatalf("Exchange answered %v, want ErrUnavailable", err)
	}
}

// post runs a setup without a browser, as the server does: the answer's
// status, headers and body.
func post(t *testing.T, req *http.Request) (*http.Response, string) {
	t.Helper()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Header.Get("Location") != "" {
		t.Errorf("a posted setup redirects to %s", resp.Header.Get("Location"))
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control %q", got)
	}
	return resp, string(b)
}

func TestPostedSetup(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	store := integration.NewMemoryStore()
	var failure error
	installed := 0
	bs := newBot(t, fake, integration.Manifest{Name: "Bot", Scopes: []integration.Scope{integration.ChatsRead}},
		store, integration.WithOnInstall(func(context.Context, integration.Installation) error {
			installed++
			return failure
		}))
	in := fake.AddInstallation("Bot", []string{"chats:read"}, nil)
	setupURL := bs.URL + integration.SetupPath

	resp, body := post(t, fake.SetupRequest(setupURL, in.ID))
	if resp.StatusCode != http.StatusNoContent || body != "" {
		t.Fatalf("setup answered %d %q", resp.StatusCode, body)
	}
	saved, err := store.Get(t.Context(), in.ID)
	if err != nil || saved.ClientSecret != fake.Credentials(in.ID).ClientSecret || saved.WebURL != fake.URL {
		t.Fatalf("saved %+v, %v", saved, err)
	}
	if installed != 1 {
		t.Fatalf("OnInstall called %d times", installed)
	}

	// What fails after the exchange answers an error too.
	failure = errors.New("no room: secret detail")
	resp, body = post(t, fake.SetupRequest(setupURL, in.ID))
	if resp.StatusCode != http.StatusInternalServerError || strings.Contains(body, "secret detail") {
		t.Fatalf("a failed OnInstall answered %d %q", resp.StatusCode, body)
	}
	failure = nil

	// The same installation id from another server: refused.
	known, _ := store.Get(t.Context(), in.ID)
	known.APIURL = "https://other.example.com"
	_ = store.Save(t.Context(), known)
	if resp, _ = post(t, fake.SetupRequest(setupURL, in.ID)); resp.StatusCode != http.StatusConflict {
		t.Fatalf("another server's installation answered %d", resp.StatusCode)
	}
}

func TestPostedSetupRefusals(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	bs := newBot(t, fake, integration.Manifest{Name: "Bot"}, integration.NewMemoryStore())
	for name, tc := range map[string]struct {
		body string
		want int
	}{
		"no body":   {"", http.StatusBadRequest},
		"not JSON":  {"code=x", http.StatusBadRequest},
		"no code":   {`{"api_url": "` + fake.URL + `"}`, http.StatusBadRequest},
		"http API":  {`{"code": "x", "api_url": "http://api.example.com"}`, http.StatusBadRequest},
		"used code": {`{"code": "x", "api_url": "` + fake.URL + `"}`, http.StatusBadGateway},
		"too large": {`{"code": "` + strings.Repeat("x", 1<<20) + `"}`, http.StatusRequestEntityTooLarge},
	} {
		t.Run(name, func(t *testing.T) {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, bs.URL+integration.SetupPath,
				strings.NewReader(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			if resp, body := post(t, req); resp.StatusCode != tc.want || body == "" || len(body) > 200 {
				t.Fatalf("answered %d %q, want %d", resp.StatusCode, body, tc.want)
			}
		})
	}

	// The parameters of the page are not read from a POST's query.
	req, _ := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		fake.SetupRedirect(
			bs.URL+integration.SetupPath,
			fake.AddInstallation("Bot", nil, nil).ID,
		),
		strings.NewReader("{}"),
	)
	if resp, _ := post(t, req); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("a POST with a query answered %d", resp.StatusCode)
	}

	rec := httptest.NewRecorder()
	bs.bot.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, integration.SetupPath, nil))
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, POST" {
		t.Fatalf("a PUT answered %d, Allow %q", rec.Code, rec.Header().Get("Allow"))
	}
}

func TestFileStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "installations.json")
	s := integration.FileStore(path)
	ctx := t.Context()
	if _, err := s.Get(ctx, "a"); !errors.Is(err, integration.ErrNoInstallation) {
		t.Fatalf("Get answered %v", err)
	}
	in := integration.Installation{ID: "a", ClientSecret: "secret", Scopes: []integration.Scope{integration.ChatsRead}}
	if err := s.Save(ctx, in); err != nil {
		t.Fatal(err)
	}
	if err := s.SetLastEventID(ctx, "a", "e1"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("file mode %v, %v", info, err)
	}

	again := integration.FileStore(path)
	got, err := again.Get(ctx, "a")
	if err != nil || got.ClientSecret != "secret" || got.Scopes[0] != integration.ChatsRead {
		t.Fatalf("Get answered %+v, %v", got, err)
	}
	if last, _ := again.LastEventID(ctx, "a"); last != "e1" {
		t.Fatalf("LastEventID answered %q", last)
	}
	if list, _ := again.List(ctx); len(list) != 1 {
		t.Fatalf("List answered %v", list)
	}
	if err = again.Delete(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	if list, _ := again.List(ctx); len(list) != 0 {
		t.Fatalf("List answered %v after Delete", list)
	}
}
