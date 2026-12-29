package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"busypeople.tech/server/pkg/integration"
)

func TestManifest(t *testing.T) {
	var bot *integration.Bot
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bot.ServeHTTP(w, r)
	}))
	defer srv.Close()
	bot = integration.New(integration.Manifest{
		Name:        "Tasks",
		Description: map[string]string{"en_US": "Watches tasks"},
		TermsURL:    "https://tasks.example/terms",
		Publisher:   integration.Publisher{Name: "Example", Email: "bots@example.com"},
		Categories:  []integration.Category{integration.CategoryProductivity},
		BaseURL:     srv.URL + "/tasks/",
		Scopes:      []integration.Scope{integration.TasksRead, integration.PagesRead},
		Events:      []integration.EventType{integration.EventPageCreated},
		Delivery:    integration.WebSocket,
		DirectChats: integration.DirectChatsReadOnly,
	}, integration.NewMemoryStore(), integration.WithLogger(quiet))
	noop := func(context.Context, *integration.Event) error { return nil }
	bot.OnTaskCreated(func(context.Context, *integration.TaskEvent) error { return nil })
	bot.OnInstallationDeleted(func(context.Context, *integration.InstallationEvent) error { return nil })
	bot.On("custom.event", noop)
	bot.On(integration.EventPageCreated, noop)

	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/tasks/manifest.json", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var got map[string]any
	if err = json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"name":         "Tasks",
		"description":  map[string]any{"en_US": "Watches tasks"},
		"terms_url":    "https://tasks.example/terms",
		"publisher":    map[string]any{"name": "Example", "email": "bots@example.com"},
		"categories":   []any{"productivity"},
		"setup_url":    srv.URL + "/tasks/setup",
		"scopes":       []any{"tasks:read", "pages:read"},
		"events":       []any{"page.created", "task.created"},
		"direct_chats": "read_only",
	}
	gotJSON, _ := json.Marshal(got)
	wantJSON, _ := json.Marshal(want)
	if string(gotJSON) != string(wantJSON) {
		t.Fatalf("manifest %s, want %s", gotJSON, wantJSON)
	}
}

func TestManifest_Validate(t *testing.T) {
	valid := func() integration.Manifest {
		return integration.Manifest{
			Name:        "Tasks",
			Description: map[string]string{"en_US": "Watches tasks"},
			HomepageURL: "https://tasks.example",
			TermsURL:    "https://tasks.example/terms",
			PrivacyURL:  "https://tasks.example/privacy",
			Publisher:   integration.Publisher{Name: "Example", Email: "bots@example.com"},
			Support:     integration.Support{Email: "help@example.com"},
			BaseURL:     "https://tasks.example",
			Scopes:      []integration.Scope{integration.TasksRead},
		}
	}
	ok := valid()
	if err := ok.Validate(); err != nil {
		t.Fatalf("a valid manifest: %v", err)
	}
	for name, tc := range map[string]struct {
		edit func(m *integration.Manifest)
		want string
	}{
		"no English description": {
			func(m *integration.Manifest) { m.Description = map[string]string{"fr_FR": "Tâches"} },
			"Description[en_US]",
		},
		"no terms":        {func(m *integration.Manifest) { m.TermsURL = "" }, "TermsURL"},
		"no publisher":    {func(m *integration.Manifest) { m.Publisher = integration.Publisher{} }, "Publisher.Name, Publisher.Email"},
		"no support":      {func(m *integration.Manifest) { m.Support = integration.Support{} }, "Support.URL or Support.Email"},
		"a license alone": {func(m *integration.Manifest) { m.License = "MIT" }, "SourceURL (with a License)"},
		"a summary without English": {
			func(m *integration.Manifest) { m.Summary = map[string]string{"fr_FR": "Tâches"} },
			"Summary[en_US]",
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := valid()
			tc.edit(&m)
			err := m.Validate()
			if !errors.Is(err, integration.ErrInvalidManifest) {
				t.Fatalf("error %v, want ErrInvalidManifest", err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q, want it to name %q", err, tc.want)
			}
		})
	}
}
