// Command hello is the smallest integration: it answers "Hello, <name>!"
// when someone mentions it. Its events come by webhook: run it behind
// https at BASE_URL, then a workspace admin adds BASE_URL/manifest.json.
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	"busypeople.tech/server/pkg/integration"
)

func main() {
	manifest := integration.Manifest{
		Name:        "Hello",
		Description: map[string]string{"en_US": "Answers \"Hello, <name>!\" when mentioned"},
		HomepageURL: "https://hello.example.com",
		TermsURL:    "https://hello.example.com/terms",
		PrivacyURL:  "https://hello.example.com/privacy",
		Publisher:   integration.Publisher{Name: "Hello Inc", Email: "dev@hello.example.com"},
		Support:     integration.Support{Email: "help@hello.example.com"},
		BaseURL:     env("BASE_URL", "https://hello.example.com"),
		Scopes:      []integration.Scope{integration.ChatsRead, integration.ChatsWrite},
	}
	if err := manifest.Validate(); err != nil {
		log.Fatal(err)
	}
	bot := integration.New(manifest, integration.FileStore("installations.json"))

	bot.OnMention(func(ctx context.Context, m *integration.Mention) error {
		return m.Reply(ctx, "Hello, "+m.Author.Name+"!")
	})

	srv := &http.Server{Addr: ":8080", Handler: bot, ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(srv.ListenAndServe())
}

// env reads an environment variable, with a default.
func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}
