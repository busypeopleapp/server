package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/forms"
	"busypeople.tech/server/pkg/integration/integrationtest"
)

// askForm asks for a name, with a context.
func askForm() *forms.Form {
	return &forms.Form{
		Title: forms.Text{"en_US": "Ask"}, Context: "request-318",
		Groups: []forms.Group{{Items: []forms.Item{
			{Type: forms.TypeText, ID: "name", Label: forms.Text{"en_US": "Name"}, Required: true},
			{
				Type:     forms.TypeSelect,
				ID:       "tags",
				Label:    forms.Text{"en_US": "Tags"},
				Multiple: true,
				Options: []forms.Option{
					{ID: "a", Label: forms.Text{"en_US": "A"}}, {ID: "b", Label: forms.Text{"en_US": "B"}},
				},
			},
			{Type: forms.TypeNumber, ID: "count", Label: forms.Text{"en_US": "Count"}},
			{Type: forms.TypeSwitch, ID: "urgent", Label: forms.Text{"en_US": "Urgent"}},
			{Type: forms.TypeSubmit, ID: "ok", Label: forms.Text{"en_US": "OK"}},
		}}},
	}
}

// formBot is a bot whose message has a button that opens a form.
type formBot struct {
	fake        *integrationtest.Server
	bot         *integration.Bot
	in, message string
	alice       string
}

func newFormBot(
	t *testing.T,
	action integration.Action,
	fn func(ctx context.Context, e *integration.FormEvent) error,
) *formBot {
	t.Helper()
	return newFormBotWith(t, []string{"chats:write"}, action, fn)
}

func newFormBotWith(
	t *testing.T,
	scopes []string,
	action integration.Action,
	fn func(ctx context.Context, e *integration.FormEvent) error,
) *formBot {
	t.Helper()
	fake := integrationtest.NewServer()
	t.Cleanup(fake.Close)
	store := integration.NewMemoryStore()
	in := fake.AddInstallation("Bot", scopes, []string{"form.opened", "form.submitted"})
	if err := store.Save(t.Context(), exchange(t, fake, in.ID)); err != nil {
		t.Fatal(err)
	}
	bs := newBot(t, fake, integration.Manifest{
		Name: "Bot", Scopes: []integration.Scope{integration.ChatsWrite},
	}, store)
	fake.SetWebhook(in.ID, bs.URL+integration.EventsPath)
	bs.bot.OnForm("ask", fn)
	c, err := bs.bot.Client(t.Context(), in.ID)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := c.PostMessage(t.Context(), integrationtest.NewID(), integration.NewMessage{
		Body: "Hi", Actions: []integration.Action{action},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &formBot{fake: fake, bot: bs.bot, in: in.ID, message: msg.ID, alice: fake.AddMember("Alice", "Martin")}
}

func (b *formBot) deliver(t *testing.T, payload []byte) {
	t.Helper()
	if status, err := b.fake.Deliver(t.Context(), b.in, payload); err != nil || status != http.StatusOK {
		t.Fatalf("webhook answered %d, %v", status, err)
	}
}

func askButton(form *forms.Form) integration.Action {
	return integration.Action{Name: map[string]string{"en_US": "Ask"}, Target: integration.OpenForm("ask", form)}
}

func TestOnForm(t *testing.T) {
	events := make(chan *integration.FormEvent, 2)
	action := askButton(nil)
	action.Once = true
	b := newFormBot(t, action, func(ctx context.Context, e *integration.FormEvent) error {
		events <- e
		if e.Opened() {
			return e.Next(ctx, askForm())
		}
		return e.Done(ctx, forms.Text{"en_US": "Thanks"}, integration.OpenTask(integrationtest.NewID()))
	})
	b.fake.SetMemberLocale(b.alice, "fr_FR")

	form, payload, err := b.fake.OpenForm(b.in, b.alice, b.message, "ask")
	if err != nil {
		t.Fatal(err)
	}
	b.deliver(t, payload)
	if e := <-events; e.Form != form || e.Actor.ID != b.alice || e.Message != b.message || e.Locale != "fr_FR" {
		t.Fatalf("opened with %+v", e)
	}
	if got := b.fake.Form(form); got.State != integrationtest.FormOpen || got.Form.Context != "" {
		t.Fatalf("the form is %+v", got)
	}

	payload, err = b.fake.SubmitForm(form, "ok", map[string]any{
		"name": "Ada", "tags": []string{"a", "b"}, "count": 2.5, "urgent": true,
	})
	if err != nil {
		t.Fatal(err)
	}
	b.deliver(t, payload)
	e := <-events
	count, given := e.Values.Number("count")
	if e.Submission != 1 || e.Button != "ok" || e.Context != "request-318" || e.App != nil ||
		e.Values.String("name") != "Ada" || !slices.Equal(e.Values.Strings("tags"), []string{"a", "b"}) ||
		count != 2.5 || !given || !e.Values.Bool("urgent") || e.Values.String("nope") != "" {
		t.Fatalf("submitted with %+v", e)
	}
	if got := b.fake.Form(form); got.State != integrationtest.FormDone || got.Message["en_US"] != "Thanks" ||
		got.Open.Type != forms.OpenTask {
		t.Fatalf("the form is %+v", got)
	}
	// Too late: it is over. And its button worked once.
	if err = e.Done(t.Context(), nil); !errors.Is(err, integration.ErrFormAnswered) {
		t.Errorf("a second answer gave %v", err)
	}
	if _, _, err = b.fake.OpenForm(b.in, b.alice, b.message, "ask"); !errors.Is(err, integrationtest.ErrNoFormButton) {
		t.Errorf("a button used once opened again: %v", err)
	}
}

func TestOnForm_manifest(t *testing.T) {
	b := newFormBot(t, askButton(askForm()), nil)
	rec := httptest.NewRecorder()
	b.bot.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, integration.ManifestPath, nil))
	var m struct {
		Events []string `json:"events"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(m.Events, []string{"form.opened", "form.submitted"}) {
		t.Fatalf("the manifest asks for %v", m.Events)
	}
}

func TestOnForm_oncePerSubmission(t *testing.T) {
	var runs atomic.Int32
	started, finish := make(chan struct{}), make(chan struct{})
	b := newFormBot(t, askButton(askForm()), func(ctx context.Context, e *integration.FormEvent) error {
		runs.Add(1)
		close(started)
		<-finish
		return e.Errors(ctx, map[string]forms.Text{"name": {"en_US": "Taken"}}, nil)
	})
	form, _, err := b.fake.OpenForm(b.in, b.alice, b.message, "ask")
	if err != nil {
		t.Fatal(err)
	}
	payload, err := b.fake.SubmitForm(form, "ok", map[string]any{"name": "Ada"})
	if err != nil {
		t.Fatal(err)
	}
	// The server sends it again while the first is still handled.
	statuses := make(chan int, 2)
	send := func() {
		status, _ := b.fake.Deliver(context.WithoutCancel(t.Context()), b.in, payload)
		statuses <- status
	}
	go send()
	<-started
	go send()
	close(finish)
	for range 2 {
		if status := <-statuses; status != http.StatusOK {
			t.Errorf("webhook answered %d", status)
		}
	}
	if n := runs.Load(); n != 1 {
		t.Errorf("handled %d times", n)
	}
	if got := b.fake.Form(form); got.Errors["name"]["en_US"] != "Taken" || got.State != integrationtest.FormOpen {
		t.Errorf("the form is %+v", got)
	}
}

func TestOnForm_otherKey(t *testing.T) {
	action := askButton(askForm())
	action.Target.Key = "other"
	b := newFormBot(t, action, func(context.Context, *integration.FormEvent) error {
		t.Error("the form of another button was handled")
		return nil
	})
	form, _, err := b.fake.OpenForm(b.in, b.alice, b.message, "other")
	if err != nil {
		t.Fatal(err)
	}
	payload, err := b.fake.SubmitForm(form, "ok", map[string]any{"name": "Ada"})
	if err != nil {
		t.Fatal(err)
	}
	b.deliver(t, payload)
	b.fake.TimeOutForm(form)
	if got := b.fake.Form(form); got.State != integrationtest.FormOpen || got.Failure != "timeout" {
		t.Errorf("the form is %+v", got)
	}
	b.fake.CancelForm(form)
	if got := b.fake.Form(form); got.State != integrationtest.FormCanceled {
		t.Errorf("the form is %+v", got)
	}
}

func TestAnswerForm_invalid(t *testing.T) {
	b := newFormBot(t, askButton(askForm()), nil)
	c, err := b.bot.Client(t.Context(), b.in)
	if err != nil {
		t.Fatal(err)
	}
	sent := len(b.fake.Posted())
	err = c.AnswerForm(t.Context(), integrationtest.NewID(), forms.Answer{
		Result: forms.ResultForm, Form: &forms.Form{Title: forms.Text{"en_US": "Ask"}},
	})
	if _, ok := errors.AsType[*forms.InvalidError](err); !ok || len(b.fake.Posted()) != sent {
		t.Errorf("a wrong form answered %v", err)
	}
	// The server says what is wrong with the form of a button.
	_, err = c.PostMessage(t.Context(), integrationtest.NewID(), integration.NewMessage{
		Body: "Hi", Actions: []integration.Action{askButton(&forms.Form{})},
	})
	if apiErr, ok := errors.AsType[*integration.APIError](err); !ok || len(apiErr.Details) == 0 ||
		!strings.HasPrefix(apiErr.Details[0], "actions[0].target.form.") {
		t.Errorf("a wrong button answered %v", err)
	}
}

// A bot replaces the button of a form once it is done.
func TestOnForm_buttonChanged(t *testing.T) {
	action := askButton(askForm())
	action.Once = true
	thanks := integration.Action{Name: map[string]string{"en_US": "Form filled, thanks"}, Disabled: true}
	got := make(chan []integration.Action, 2)
	b := newFormBot(t, action, func(ctx context.Context, e *integration.FormEvent) error {
		if err := e.Done(ctx, nil); err != nil {
			return err
		}
		for _, with := range []integration.Action{action, thanks} {
			msg, err := e.Client().EditMessage(ctx, e.Chat, e.Message,
				integration.MessageEdit{Actions: []integration.Action{with}})
			if err != nil {
				return err
			}
			got <- msg.Actions()
		}
		return nil
	})
	form, _, err := b.fake.OpenForm(b.in, b.alice, b.message, "ask")
	if err != nil {
		t.Fatal(err)
	}
	payload, err := b.fake.SubmitForm(form, "ok", map[string]any{"name": "Ann"})
	if err != nil {
		t.Fatal(err)
	}
	b.deliver(t, payload)
	if again := <-got; len(again) != 1 || again[0].Used == nil || again[0].Used.By != b.alice {
		t.Fatalf("given again, the button is %+v", again)
	}
	if after := <-got; len(after) != 1 || !after[0].Disabled || after[0].Name["en_US"] != "Form filled, thanks" {
		t.Fatalf("the button became %+v", after)
	}
	if _, _, err = b.fake.OpenForm(b.in, b.alice, b.message, "ask"); !errors.Is(err, integrationtest.ErrNoFormButton) {
		t.Fatalf("the disabled button answered %v", err)
	}
}
