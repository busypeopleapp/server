package booking_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/examples/form/internal/booking"
	"busypeople.tech/server/pkg/integration/forms"
	"busypeople.tech/server/pkg/integration/integrationtest"
)

// next is the first such day of the week, from tomorrow.
func next(day time.Weekday) string {
	at := time.Now().UTC().AddDate(0, 0, 1)
	for at.Weekday() != day {
		at = at.AddDate(0, 0, 1)
	}
	return at.Format(time.DateOnly)
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !cond(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func TestBooking(t *testing.T) {
	for name, delivery := range map[string]integration.Delivery{
		"by webhook": integration.Webhook, "over the WebSocket": integration.WebSocket,
	} {
		t.Run(name, func(t *testing.T) { testBooking(t, delivery) })
	}
}

//nolint:gocognit // one form, from its button to its end
func testBooking(t *testing.T, delivery integration.Delivery) {
	t.Helper()
	fake := integrationtest.NewServer()
	defer fake.Close()
	var bot *integration.Bot
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { bot.ServeHTTP(w, r) }))
	defer srv.Close()
	bot = integration.New(integration.Manifest{
		Name: "Visits", BaseURL: srv.URL, Delivery: delivery,
		Scopes: []integration.Scope{integration.ChatsRead, integration.ChatsWrite},
	}, integration.NewMemoryStore(), integration.WithHTTPClient(fake.Client()))
	booking.Register(bot)

	in := fake.AddInstallation("Visits", []string{"chats:read", "chats:write"},
		[]string{"bot.mentioned", "form.opened", "form.submitted"})
	rec := httptest.NewRecorder()
	bot.ServeHTTP(rec, fake.SetupRequest(integration.SetupPath, in.ID))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("the setup answered %d", rec.Code)
	}
	// deliver sends an event: over the WebSocket, the fake did already.
	deliver := func(payload []byte) {
		t.Helper()
		if delivery == integration.WebSocket {
			return
		}
		if status, err := fake.Deliver(t.Context(), in.ID, payload); err != nil || status != http.StatusOK {
			t.Fatalf("the webhook answered %d, %v", status, err)
		}
	}
	if delivery == integration.Webhook {
		fake.SetWebhook(in.ID, srv.URL+integration.EventsPath)
	} else {
		ctx, cancel := context.WithCancel(t.Context())
		stopped := make(chan struct{})
		go func() { defer close(stopped); _ = bot.Stream(ctx) }()
		defer func() { cancel(); <-stopped }()
		waitFor(t, "the socket", func() bool { return fake.Sockets(in.ID) == 1 })
	}

	alice := fake.AddMember("Alice", "Martin")
	deliver(fake.EmitMessageMention(in.ID, alice, integrationtest.NewID(), "book"))
	waitFor(t, "the button", func() bool { return len(fake.Posted()) == 1 })
	var message struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(fake.Posted()[0].Body, &message); err != nil {
		t.Fatal(err)
	}
	form, asked, err := fake.OpenForm(in.ID, alice, message.ID, booking.Key)
	if err != nil || asked != nil {
		t.Fatalf("the form did not open at once: %v", err)
	}
	// submit submits a step the bot must answer.
	submit := func(button string, values map[string]any) integrationtest.Form {
		t.Helper()
		payload, submitErr := fake.SubmitForm(form, button, values)
		if submitErr != nil {
			t.Fatal(submitErr)
		}
		deliver(payload)
		waitFor(t, "the answer", func() bool { return fake.Form(form).State != integrationtest.FormWaiting })
		return fake.Form(form)
	}

	// The server refuses what breaks the rules: the bot hears nothing.
	_, err = fake.SubmitForm(form, booking.ButtonNext, map[string]any{booking.InputDay: "2020-01-06"})
	broken, ok := errors.AsType[*integrationtest.BrokenRulesError](err)
	if !ok || !slices.Equal(broken.Fields[booking.InputDay], []forms.Rule{forms.RuleMin}) {
		t.Fatalf("a day in the past answered %v", err)
	}

	// The bot refuses a value, then gives the second step.
	got := submit(booking.ButtonNext, map[string]any{booking.InputDay: next(time.Sunday)})
	if got.State != integrationtest.FormOpen || got.Errors[booking.InputDay]["en_US"] != "No visits on weekends" {
		t.Fatalf("a Sunday answered %+v", got)
	}
	monday := next(time.Monday)
	got = submit(booking.ButtonNext, map[string]any{booking.InputDay: monday})
	if got.Form == nil || got.Form.Groups[0].Items[0].ID != booking.InputTime || got.Form.Context != "" {
		t.Fatalf("the second step is %+v", got.Form)
	}
	got = submit(booking.ButtonBack, nil)
	if got.Form.Groups[0].Items[0].Value != monday {
		t.Fatalf("back to %+v", got.Form)
	}
	submit(booking.ButtonNext, map[string]any{booking.InputDay: monday})
	got = submit(booking.ButtonBook, map[string]any{booking.InputTime: "11:00"})
	if got.State != integrationtest.FormDone || got.Message["en_US"] != "Booked on "+monday+" at 11:00" {
		t.Fatalf("booked with %+v", got)
	}
}
