// Command form is an integration that books visits with a form in two
// steps: mention it, and it answers with a button that opens the form.
package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/examples/form/internal/booking"
)

func main() {
	manifest := integration.Manifest{
		Name:        "Visits",
		Description: map[string]string{"en_US": "Books visits, from a form"},
		HomepageURL: "https://visits.example.com",
		TermsURL:    "https://visits.example.com/terms",
		PrivacyURL:  "https://visits.example.com/privacy",
		Publisher:   integration.Publisher{Name: "Visits Inc", Email: "dev@visits.example.com"},
		Support:     integration.Support{Email: "help@visits.example.com"},
		BaseURL:     env("BASE_URL", "https://visits.example.com"),
		Scopes:      []integration.Scope{integration.ChatsRead, integration.ChatsWrite},
	}
	if err := manifest.Validate(); err != nil {
		log.Fatal(err)
	}
	bot := integration.New(manifest, integration.FileStore("installations.json"))
	booking.Register(bot)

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
