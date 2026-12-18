// Command hello-ws is the hello integration receiving its events over the
// realtime WebSocket instead of webhooks: it opens the connections
// itself, so nothing has to reach it but its manifest and setup page.
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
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
		Delivery:    integration.WebSocket,
	}
	if err := manifest.Validate(); err != nil {
		log.Fatal(err)
	}
	bot := integration.New(manifest, integration.FileStore("installations.json"))

	bot.OnMention(func(ctx context.Context, m *integration.Mention) error {
		return m.Reply(ctx, "Hello, "+m.Author.Name+"!")
	})

	// Serves /manifest.json and /setup only.
	srv := &http.Server{Addr: ":8080", Handler: bot, ReadHeaderTimeout: 10 * time.Second}
	go func() { log.Fatal(srv.ListenAndServe()) }()

	// One socket per installation, new ones included.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	log.Println(bot.Stream(ctx))
}

// env reads an environment variable, with a default.
func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}
