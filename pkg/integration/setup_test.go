package integration_test

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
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
