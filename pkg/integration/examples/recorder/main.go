// Command recorder is an integration that records the calls it is invited
// to: one Ogg file per person who accepts, on this machine. It says who it
// records on a page written live, in its own folder, and sends the page to
// who invited it.
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/call"
	"busypeople.tech/server/pkg/integration/examples/recorder/internal/recording"
)

// english is the locale every text needs.
const english = "en_US"

func main() {
	manifest := integration.Manifest{
		Name:        "Recorder",
		Description: map[string]string{english: "Records the calls it is invited to, one file per person who accepts"},
		HomepageURL: "https://recorder.example.com",
		TermsURL:    "https://recorder.example.com/terms",
		PrivacyURL:  "https://recorder.example.com/privacy",
		Publisher:   integration.Publisher{Name: "Recorder Inc", Email: "dev@recorder.example.com"},
		Support:     integration.Support{Email: "help@recorder.example.com"},
		BaseURL:     env("BASE_URL", "https://recorder.example.com"),
		Scopes:      []integration.Scope{integration.CallsRead, integration.ChatsWrite, integration.PagesWrite},
		Delivery:    integration.WebSocket,
	}
	if err := manifest.Validate(); err != nil {
		log.Fatal(err)
	}
	bot := integration.New(manifest, integration.FileStore("installations.json"))

	// Joins every call the bot is invited to, by someone in it or as an
	// attendee of the meeting.
	calls := call.Attend(bot, call.Options{
		Reason: map[string]string{
			english: "I record this call, one file per person who accepts.",
			"fr_FR": "J'enregistre cet appel, un fichier par personne qui accepte.",
		},
		PrivacyURL: map[string]string{english: manifest.PrivacyURL},
		ResumeFor:  5 * time.Minute,
	}, func(ctx context.Context, c *call.Call) {
		if err := recording.Record(ctx, c, env("RECORDINGS", "recordings")); err != nil {
			log.Printf("call %s: %v", c.Info().Call, err)
		}
	})

	// Serves /manifest.json and /setup only.
	srv := &http.Server{Addr: ":8080", Handler: bot, ReadHeaderTimeout: 10 * time.Second}
	go func() { log.Fatal(srv.ListenAndServe()) }()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// Comes back to the calls a previous run was in, while the bot gets its
	// events: a server that restarts too may take minutes to answer.
	go func() {
		if err := calls.Resume(ctx); err != nil {
			log.Print(err)
		}
	}()
	log.Println(bot.Stream(ctx))

	// Leaves the calls, and gives the recordings the time to end.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := calls.Leave(ctx); err != nil {
		log.Print(err)
	}
}

// env reads an environment variable, with a default.
func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}
