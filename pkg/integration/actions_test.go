package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/integrationtest"
)

func TestActions(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	in := fake.AddInstallation("Bot", []string{"chats:write"}, []string{"message.action"})
	c := integration.NewClient(exchange(t, fake, in.ID), integration.WithHTTPClient(fake.Client()))
	chat := integrationtest.NewID()

	msg, err := c.PostMessage(t.Context(), chat, integration.NewMessage{
		Body: "The notes are ready",
		Actions: []integration.Action{
			{
				Name:  map[string]string{"en_US": "Open", "fr_FR": "Ouvrir"},
				Style: integration.ActionPrimary, Target: integration.OpenPage("p"),
			},
			{Name: map[string]string{"en_US": "Done"}, Target: integration.Callback("done"), Once: true},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := msg.Actions(); len(got) != 2 || got[0].Name["fr_FR"] != "Ouvrir" ||
		got[0].Target != integration.OpenPage("p") || !got[1].Once {
		t.Fatalf("posted with the actions %+v", got)
	}

	// Kept, then replaced, then removed.
	for _, tc := range []struct {
		edit integration.MessageEdit
		sent string
		want int
	}{
		{integration.MessageEdit{Body: "Ready"}, `{"body":"Ready"}`, 2},
		{
			integration.MessageEdit{Actions: []integration.Action{
				{Name: map[string]string{"en_US": "Settings"}, Target: integration.OpenSettings()},
			}},
			`{"actions":[{"name":{"en_US":"Settings"},"target":{"type":"settings"}}]}`, 1,
		},
		{
			integration.MessageEdit{Actions: []integration.Action{
				{Name: map[string]string{"en_US": "Thanks"}, Disabled: true},
			}},
			`{"actions":[{"name":{"en_US":"Thanks"},"disabled":true}]}`, 1,
		},
		{integration.MessageEdit{Actions: []integration.Action{}}, `{"actions":[]}`, 0},
	} {
		msg, err = c.EditMessage(t.Context(), chat, msg.ID, tc.edit)
		if err != nil || msg.Body != "Ready" || len(msg.Actions()) != tc.want {
			t.Fatalf("EditMessage answered %+v, %v", msg, err)
		}
		posted := fake.Posted()
		last := posted[len(posted)-1]
		if last.Kind != "message_edit" || string(last.Body) != tc.sent {
			t.Fatalf("sent %s %s, want %s", last.Kind, last.Body, tc.sent)
		}
	}

	_, err = c.EditMessage(t.Context(), chat, integrationtest.NewID(), integration.MessageEdit{Body: "x"})
	if !errors.Is(err, integration.ErrNotFound) {
		t.Errorf("EditMessage answered %v for an unknown message", err)
	}
}

func TestEditMessage_wrongDisabled(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	in := fake.AddInstallation("Bot", []string{"chats:write"}, nil)
	c := integration.NewClient(exchange(t, fake, in.ID), integration.WithHTTPClient(fake.Client()))
	name := map[string]string{"en_US": "Thanks"}
	chat := integrationtest.NewID()
	msg, err := c.PostMessage(t.Context(), chat, integration.NewMessage{Body: "x"})
	if err != nil {
		t.Fatal(err)
	}
	for want, action := range map[string]integration.Action{
		"actions[0].disabled": {Name: name, Disabled: true, Target: integration.Callback("a")},
		"actions[0].target":   {Name: name},
	} {
		_, err = c.EditMessage(t.Context(), chat, msg.ID,
			integration.MessageEdit{Actions: []integration.Action{action}})
		apiErr, ok := errors.AsType[*integration.APIError](err)
		if !ok || len(apiErr.Details) != 1 || !strings.HasPrefix(apiErr.Details[0], want) {
			t.Errorf("EditMessage answered %v, want %s", err, want)
		}
	}
}

func TestActionTargets(t *testing.T) {
	for want, target := range map[string]integration.ActionTarget{
		`{"type":"page","id":"1"}`:                       integration.OpenPage("1"),
		`{"type":"task","id":"1"}`:                       integration.OpenTask("1"),
		`{"type":"chat","id":"1"}`:                       integration.OpenChat("1"),
		`{"type":"event","id":"1"}`:                      integration.OpenEvent("1"),
		`{"type":"project","id":"1"}`:                    integration.OpenProject("1"),
		`{"type":"url","url":"https://bot.example.com"}`: integration.OpenURL("https://bot.example.com"),
		`{"type":"settings"}`:                            integration.OpenSettings(),
		`{"type":"integration"}`:                         integration.OpenIntegration(),
		`{"type":"reminders"}`:                           integration.OpenReminders(),
		`{"type":"callback","key":"done"}`:               integration.Callback("done"),
	} {
		if got, _ := json.Marshal(target); string(got) != want {
			t.Errorf("target %s, want %s", got, want)
		}
	}
}

func TestOnMessageAction(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	store := integration.NewMemoryStore()
	in := fake.AddInstallation("Bot", []string{"chats:write"}, []string{"message.action"})
	if err := store.Save(t.Context(), exchange(t, fake, in.ID)); err != nil {
		t.Fatal(err)
	}
	bs := newBot(t, fake, integration.Manifest{
		Name: "Bot", Scopes: []integration.Scope{integration.ChatsWrite},
	}, store)
	fake.SetWebhook(in.ID, bs.URL+integration.EventsPath)
	edited := make(chan string, 1)
	bs.bot.OnMessageAction(func(ctx context.Context, e *integration.MessageActionEvent) error {
		m, err := e.Client().EditMessage(ctx, e.Chat, e.Message.ID, integration.MessageEdit{
			Body: e.Key + " by " + e.Actor.ID, Actions: []integration.Action{},
		})
		if err != nil {
			return err
		}
		edited <- m.Body
		return nil
	})

	c, err := bs.bot.Client(t.Context(), in.ID)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := c.PostMessage(t.Context(), integrationtest.NewID(), integration.NewMessage{
		Body:    "Approve?",
		Actions: []integration.Action{{Name: map[string]string{"en_US": "Yes"}, Target: integration.Callback("yes")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	alice := fake.AddMember("Alice", "Martin")
	payload := fake.EmitMessageAction(in.ID, alice, msg.ID, "yes")
	if status, derr := fake.Deliver(t.Context(), in.ID, payload); derr != nil || status != http.StatusOK {
		t.Fatalf("webhook answered %d, %v", status, derr)
	}
	select {
	case body := <-edited:
		if body != "yes by "+alice {
			t.Fatalf("edited to %q", body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no action event")
	}
	if fake.EmitMessageAction(in.ID, alice, integrationtest.NewID(), "yes") != nil {
		t.Error("an action of an unknown message was emitted")
	}
}
