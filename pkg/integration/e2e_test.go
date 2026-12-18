package integration_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/integrationtest"
)

// helloManifest is the manifest of the examples' hello bot.
func helloManifest(delivery integration.Delivery) integration.Manifest {
	return integration.Manifest{
		Name:     "Hello",
		Scopes:   []integration.Scope{integration.ChatsRead, integration.ChatsWrite},
		Delivery: delivery,
	}
}

// helloHandler is the examples' hello handler.
func helloHandler(ctx context.Context, m *integration.Mention) error {
	return m.Reply(ctx, "Hello, "+m.Author.Name+"!")
}

// messageBody reads a message posted.
func messageBody(t *testing.T, p integrationtest.Posted) (string, string) {
	t.Helper()
	var m struct {
		Body       string `json:"body"`
		ThreadRoot string `json:"thread_root"`
	}
	if err := json.Unmarshal(p.Body, &m); err != nil {
		t.Fatal(err)
	}
	return m.Body, m.ThreadRoot
}

func TestHelloWebhook(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	store := integration.NewMemoryStore()
	bs := newBot(t, fake, helloManifest(integration.Webhook), store)
	bs.bot.OnMention(helloHandler)

	// The manifest the admin adds.
	resp, err := http.Get(bs.URL + integration.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&manifest)
	_ = resp.Body.Close()
	if manifest["setup_url"] != bs.URL+"/setup" || manifest["webhook_url"] != bs.URL+"/events" ||
		!slices.Equal(manifest["events"].([]any), []any{"bot.mentioned"}) {
		t.Fatalf("unexpected manifest %v", manifest)
	}

	// The setup: the admin's browser comes back to the workspace.
	in := fake.AddInstallation("Hello", []string{"chats:read", "chats:write"}, []string{"bot.mentioned"})
	resp = bs.setUp(t, fake, in.ID)
	if resp.StatusCode != http.StatusFound ||
		resp.Header.Get("Location") != fake.URL+"/workspace/integrations/"+in.ID {
		t.Fatalf("setup answered %d to %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	saved, err := store.Get(t.Context(), in.ID)
	if err != nil || saved.ClientSecret != fake.Credentials(in.ID).ClientSecret || saved.BotID != in.BotID {
		t.Fatalf("installation not saved: %v %+v", err, saved)
	}

	// A mention, delivered twice: answered once, in its thread.
	fake.SetWebhook(in.ID, bs.URL+integration.EventsPath)
	alice := fake.AddMember("Alice", "Martin")
	chat := integrationtest.NewID()
	payload := fake.EmitMessageMention(in.ID, alice, chat, "<@"+in.BotID+"> hi")
	for range 2 {
		status, errDeliver := fake.Deliver(t.Context(), in.ID, payload)
		if errDeliver != nil || status != http.StatusOK {
			t.Fatalf("webhook answered %d, %v", status, errDeliver)
		}
	}
	eventually(t, "the reply", func() bool { return len(fake.Posted()) > 0 })
	time.Sleep(50 * time.Millisecond)
	got := fake.Posted()
	if len(got) != 1 || got[0].Path != "/chats/"+chat+"/messages" {
		t.Fatalf("unexpected posts %+v", got)
	}
	body, root := messageBody(t, got[0])
	var e struct {
		Object struct {
			ThreadRoot string `json:"thread_root"`
		} `json:"object"`
	}
	_ = json.Unmarshal(payload, &e)
	if body != "Hello, Alice Martin!" || root != e.Object.ThreadRoot {
		t.Fatalf("unexpected reply %q in %q", body, root)
	}

	// A replayed webhook, signed 6 minutes ago, is refused.
	status, _ := fake.DeliverAt(t.Context(), in.ID, fake.EmitMessageMention(in.ID, alice, chat, "hi"),
		time.Now().Add(-6*time.Minute))
	if status != http.StatusUnauthorized {
		t.Fatalf("stale webhook answered %d", status)
	}
}

func TestHelloWebSocket(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	store := integration.NewMemoryStore()
	bs := newBot(t, fake, helloManifest(integration.WebSocket), store)
	bs.bot.OnMention(helloHandler)
	gaps := make(chan *integration.Gap, 1)
	bs.bot.OnGap(func(_ context.Context, g *integration.Gap) error {
		gaps <- g
		return nil
	})

	resp, err := http.Get(bs.URL + integration.EventsPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("the WebSocket bot serves a webhook: %d", resp.StatusCode)
	}

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- bs.bot.Stream(ctx) }()

	// Set up while streaming: its socket opens.
	in := fake.AddInstallation("Hello", []string{"chats:read", "chats:write"}, []string{"bot.mentioned"})
	if resp = bs.setUp(t, fake, in.ID); resp.StatusCode != http.StatusFound {
		t.Fatalf("setup answered %d", resp.StatusCode)
	}
	eventually(t, "the socket", func() bool { return fake.Sockets(in.ID) == 1 })

	alice := fake.AddMember("Alice", "Martin")
	chat := integrationtest.NewID()
	fake.EmitMessageMention(in.ID, alice, chat, "<@"+in.BotID+"> hi")
	eventually(t, "the live reply", func() bool { return len(fake.Posted()) == 1 })

	// The server stops: events stored meanwhile come with the catch-up.
	fake.CloseSockets(in.ID, 1001)
	eventually(t, "the socket closed", func() bool { return fake.Sockets(in.ID) == 0 })
	again := fake.EmitMessageMention(in.ID, alice, chat, "<@"+in.BotID+"> again")
	var caughtUp struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(again, &caughtUp)
	eventually(t, "the caught up reply", func() bool { return len(fake.Posted()) == 2 })
	eventually(t, "the socket reopened", func() bool { return fake.Sockets(in.ID) == 1 })
	// The bot keeps the event's id after its handler returned, so after
	// the reply: wait for it, or it overwrites the id set below.
	eventually(t, "the last event id kept", func() bool {
		last, _ := store.LastEventID(t.Context(), in.ID)
		return last == caughtUp.ID
	})

	// A last event id the server no longer stores: a gap.
	_ = store.SetLastEventID(t.Context(), in.ID, integrationtest.NewID())
	fake.CloseSockets(in.ID, 1011)
	select {
	case g := <-gaps:
		if g.Installation != in.ID || g.Client == nil {
			t.Fatalf("unexpected gap %+v", g)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no gap")
	}
	eventually(t, "the socket reopened", func() bool { return fake.Sockets(in.ID) == 1 })

	// The secret rotated: the socket stops until the setup runs again.
	redirect := fake.RotateSecret(in.ID, bs.URL+integration.SetupPath)
	eventually(t, "the socket closed", func() bool { return fake.Sockets(in.ID) == 0 })
	time.Sleep(1500 * time.Millisecond)
	if n := fake.Sockets(in.ID); n != 0 {
		t.Fatalf("a revoked installation reconnected: %d sockets", n)
	}
	if resp = follow(t, redirect); resp.StatusCode != http.StatusFound {
		t.Fatalf("setup answered %d", resp.StatusCode)
	}
	eventually(t, "the socket after the new setup", func() bool { return fake.Sockets(in.ID) == 1 })
	fake.EmitMessageMention(in.ID, alice, chat, "<@"+in.BotID+"> back")
	eventually(t, "the reply after the new setup", func() bool { return len(fake.Posted()) == 3 })
	for _, p := range fake.Posted() {
		if body, _ := messageBody(t, p); body != "Hello, Alice Martin!" {
			t.Fatalf("unexpected reply %q", body)
		}
	}

	cancel()
	if err = <-done; err != context.Canceled { //nolint:errorlint // returned as is
		t.Fatalf("Stream answered %v", err)
	}
}

func TestStreamIntegrationsOff(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	store := integration.NewMemoryStore()
	in := fake.AddInstallation("Hello", []string{"chats:read"}, nil)
	if err := store.Save(t.Context(), exchange(t, fake, in.ID)); err != nil {
		t.Fatal(err)
	}
	bs := newBot(t, fake, helloManifest(integration.WebSocket), store)
	events := make(chan string, 4)
	bs.bot.On("custom.event", func(_ context.Context, e *integration.Event) error {
		var o struct {
			Value string `json:"value"`
		}
		if err := e.Decode(&o); err != nil {
			return err
		}
		events <- o.Value
		return nil
	})

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() { _ = bs.bot.Stream(ctx) }()
	eventually(t, "the socket", func() bool { return fake.Sockets(in.ID) == 1 })

	// An event type the SDK does not know reaches On.
	fake.Emit(in.ID, "custom.event", nil, map[string]string{"value": "raw"})
	select {
	case v := <-events:
		if v != "raw" {
			t.Fatalf("unexpected value %q", v)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no custom event")
	}

	// Integrations off: 4403, then the stream waits (30 s at least).
	fake.SetOff(true)
	eventually(t, "the socket closed", func() bool { return fake.Sockets(in.ID) == 0 })
	time.Sleep(1500 * time.Millisecond)
	if fake.Sockets(in.ID) != 0 {
		t.Fatal("reconnected while integrations are off")
	}

	// On again: the stream comes back by itself, later.
	fake.SetOff(false)
}
