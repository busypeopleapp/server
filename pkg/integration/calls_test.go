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

func TestCallEvents(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	bs := newBot(t, fake, integration.Manifest{
		Name: "Bot", Scopes: []integration.Scope{integration.CallsRead},
	}, integration.NewMemoryStore())
	var (
		invited *integration.CallInvitedEvent
		consent *integration.CallConsentEvent
		removed *integration.CallBotRemovedEvent
		ended   *integration.CallEndedEvent
	)
	bs.bot.OnCallInvited(func(_ context.Context, e *integration.CallInvitedEvent) error {
		invited = e
		return nil
	})
	bs.bot.OnCallConsentChanged(func(_ context.Context, e *integration.CallConsentEvent) error {
		consent = e
		return nil
	})
	bs.bot.OnCallBotRemoved(func(_ context.Context, e *integration.CallBotRemovedEvent) error {
		removed = e
		return nil
	})
	bs.bot.OnCallEnded(func(_ context.Context, e *integration.CallEndedEvent) error {
		ended = e
		return nil
	})
	resp, err := http.Get(bs.URL + integration.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Events []string `json:"events"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&manifest)
	_ = resp.Body.Close()
	if got := strings.Join(manifest.Events, " "); got !=
		"call.bot_removed call.consent_changed call.ended call.invited" {
		t.Errorf("the manifest asks for %s", got)
	}
	in := fake.AddInstallation("Bot", []string{"calls:read"}, manifest.Events)
	bs.setUp(t, fake, in.ID)
	fake.SetWebhook(in.ID, bs.URL+integration.EventsPath)
	deliver := func(payload []byte) {
		t.Helper()
		if status, errDeliver := fake.Deliver(t.Context(), in.ID, payload); status != http.StatusOK {
			t.Fatalf("webhook answered %d, %v", status, errDeliver)
		}
	}

	alice := fake.AddMember("Alice", "Martin")
	id, payload := fake.InviteToCall(in.ID, alice, map[string]any{
		"kind": "topic", "started_at": time.Now().Add(-time.Minute),
		"task": map[string]any{"id": integrationtest.NewID(), "number": 12, "name": "Fix it", "url": "https://x"},
	})
	deliver(payload)
	c := invited.Call
	if c.ID != id || c.State != integration.CallInvited || c.Kind != integration.CallInTopic || c.Task.Number != 12 ||
		c.InvitedBy.User != alice || c.ExpiresAt == nil || c.Participants[0].Answer != integration.AnswerNone {
		t.Errorf("unexpected call %+v", c)
	}
	deliver(fake.AnswerCall(id, alice, "accepted"))
	if p := consent.Participant; consent.ID != id || consent.Call != c.Call || p.Name != "Alice Martin" ||
		p.User != alice || p.External || p.Answer != integration.AnswerAccepted {
		t.Errorf("unexpected answer %+v", consent)
	}
	deliver(fake.EndCall(id, "initiator"))
	if ended.ID != id || ended.Reason != "initiator" || ended.Duration < time.Minute {
		t.Errorf("unexpected end %+v", ended)
	}
	id, _ = fake.InviteToCall(in.ID, alice, nil)
	deliver(fake.RemoveFromCall(id, "removed"))
	if removed.ID != id || removed.Reason != integration.BotRemoved {
		t.Errorf("unexpected removal %+v", removed)
	}
}

func TestCallRoutes(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	in := fake.AddInstallation("Bot", []string{"calls:read"}, nil)
	c := integration.NewClient(exchange(t, fake, in.ID), integration.WithHTTPClient(fake.Client()))
	ctx := t.Context()
	id, _ := fake.InviteToCall(in.ID, fake.AddMember("Alice", "Martin"), nil)
	if list, err := c.ListCalls(ctx); err != nil || len(list) != 1 || list[0].ID != id {
		t.Fatalf("ListCalls answered %+v, %v", list, err)
	}
	join := integration.CallJoin{Device: "bot"}
	if _, err := c.JoinCall(ctx, id, join); err == nil {
		t.Error("joined without a reason")
	}
	join.Reason = map[string]string{"en_US": "Because"}
	join.PrivacyURL = map[string]string{"en_US": "https://bot.example.com/privacy"}
	access, err := c.JoinCall(ctx, id, join)
	if err != nil || access.SFU.URL == "" || access.SFU.Token == "" || access.Call.State != integration.CallListening {
		t.Fatalf("JoinCall answered %+v, %v", access, err)
	}
	if err = c.LeaveCall(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err = c.GetCall(ctx, id); err == nil {
		t.Error("read a call left")
	}
	if _, err = c.GetCall(ctx, integrationtest.NewID()); !errors.Is(err, integration.ErrNotFound) {
		t.Errorf("GetCall answered %v", err)
	}
}
