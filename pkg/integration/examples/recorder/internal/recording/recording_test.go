package recording_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pion/webrtc/v4/pkg/media/oggreader"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/call"
	"busypeople.tech/server/pkg/integration/examples/recorder/internal/recording"
	"busypeople.tech/server/pkg/integration/integrationtest"
	"busypeople.tech/server/pkg/integration/integrationtest/calltest"
)

func TestRecord(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	media := calltest.NewServer(fake)
	defer media.Shutdown()
	alice, bob, carol := fake.AddMember(
		"Alice",
		"Martin",
	), fake.AddMember(
		"Bob",
		"Stone",
	), fake.AddMember(
		"Carol",
		"../x",
	)
	in := fake.AddInstallation("Recorder", []string{"calls:read", "chats:write", "pages:write"}, nil)

	bot := integration.New(integration.Manifest{Name: "Recorder", Delivery: integration.WebSocket},
		integration.NewMemoryStore(), integration.WithHTTPClient(fake.Client()),
		integration.WithLogger(slog.New(slog.DiscardHandler)))
	bot.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, fake.SetupRedirect("/setup", in.ID), nil))
	root, over := t.TempDir(), make(chan error, 1)
	calls := call.Attend(bot, call.Options{
		Reason:     map[string]string{"en_US": "I record."},
		PrivacyURL: map[string]string{"en_US": "https://recorder.example.com/privacy"},
	}, func(ctx context.Context, c *call.Call) { over <- recording.Record(ctx, c, root) })
	defer calls.Close()

	id, _ := fake.InviteToCall(in.ID, alice, nil)
	if err := calls.Resume(t.Context()); err != nil {
		t.Fatal(err)
	}
	fake.AnswerCall(id, alice, "accepted")
	fake.AnswerCall(id, bob, "refused")
	fake.AnswerCall(id, carol, "accepted")
	speak(media, id, alice, bob, carol)
	if pages := fake.Pages(); len(pages) != 1 || !pages[0].Live || pages[0].Access.Entries[0].Level != "view" {
		t.Errorf("unexpected pages during the call: %+v", pages)
	}
	fake.EndCall(id, "initiator")
	if err := <-over; err != nil {
		t.Fatal(err)
	}

	checkFiles(t, root)
	checkPage(t, fake, in.ID, alice)
}

// speak makes people speak at once in a call, for 1.5 s.
func speak(media *calltest.Server, id string, users ...string) {
	var wg sync.WaitGroup
	for _, user := range users {
		voice := media.Speak(id, user, "laptop")
		wg.Go(func() {
			for range 75 {
				voice.Play([]byte{0xf8, 1})
			}
		})
	}
	wg.Wait()
}

// checkFiles checks there is one playable file per person who accepted,
// as long as the other.
func checkFiles(t *testing.T, root string) {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(root, "*", "*"))
	if len(files) != 2 {
		t.Fatalf("recorded %v", files)
	}
	first, second := length(t, files[0]), length(t, files[1])
	if first < time.Second || (first-second).Abs() > 100*time.Millisecond {
		t.Errorf("the files last %s and %s", first, second)
	}
}

// checkPage checks the page, and that who invited the bot got it.
func checkPage(t *testing.T, fake *integrationtest.Server, installation, alice string) {
	t.Helper()
	page := fake.Pages()[0]
	if page.Live || page.Access.Entries[0].Level != "edit" || page.Access.Entries[0].PrincipalID != alice ||
		strings.Count(page.Markdown, ".ogg") != 2 || strings.Contains(page.Markdown, "Bob") {
		t.Errorf("unexpected page %+v", page)
	}
	posted := fake.Posted()
	last := posted[len(posted)-1]
	var m struct {
		Body string `json:"body"`
	}
	_ = json.Unmarshal(last.Body, &m)
	if last.Path != "/chats/"+fake.DirectChat(installation, alice)+"/messages" ||
		!strings.Contains(m.Body, "/docs/"+page.ID) {
		t.Errorf("unexpected message %s to %s", last.Body, last.Path)
	}
}

// length reads a file, and tells how long it lasts.
func length(t *testing.T, path string) time.Duration {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	r, _, err := oggreader.NewWith(f)
	if err != nil {
		t.Fatal(err)
	}
	var samples uint64
	for {
		_, header, errPage := r.ParseNextPage()
		if errors.Is(errPage, io.EOF) {
			return time.Duration(samples) * time.Second / 48000
		}
		if errPage != nil {
			t.Fatal(errPage)
		}
		samples = header.GranulePosition
	}
}
