package integration_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"testing"
	"time"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/integrationtest"
)

// The signature test vector, shared with the server's
// integrations.SignWebhook test: both sides sign alike.
const (
	vectorSecret    = "test-signing-secret"
	vectorTimestamp = 1765190520
	vectorBody      = `{"id":"0193b8c4-7e2a-7c3d-9f00-5b1e2a3c4d5e","type":"bot.mentioned"}`
	vectorSignature = "v1=18d12ee4a6affc7e44073b0cf4cf73c959a915b3ab77f4b53099089fdd3b642c"
)

func TestSignVector(t *testing.T) {
	if got := integration.Sign(vectorSecret, vectorTimestamp, []byte(vectorBody)); got != vectorSignature {
		t.Fatalf("Sign gave %s, want %s", got, vectorSignature)
	}
	if got := integrationtest.SignWebhook(vectorSecret, vectorTimestamp, []byte(vectorBody)); got != vectorSignature {
		t.Fatalf("the fake signs %s, want %s", got, vectorSignature)
	}
}

func TestVerifySignature(t *testing.T) {
	at := time.Unix(vectorTimestamp, 0)
	ts := strconv.Itoa(vectorTimestamp)
	body := []byte(vectorBody)
	for name, tc := range map[string]struct {
		secret, timestamp, signature string
		body                         []byte
		now                          time.Time
		want                         error
	}{
		"valid":              {vectorSecret, ts, vectorSignature, body, at.Add(4 * time.Minute), nil},
		"one of several":     {vectorSecret, ts, "v1=00, " + vectorSignature, body, at, nil},
		"other secret":       {"other", ts, vectorSignature, body, at, integration.ErrBadSignature},
		"other body":         {vectorSecret, ts, vectorSignature, []byte("{}"), at, integration.ErrBadSignature},
		"other timestamp":    {vectorSecret, "1765190521", vectorSignature, body, at, integration.ErrBadSignature},
		"no version":         {vectorSecret, ts, vectorSignature[3:], body, at, integration.ErrBadSignature},
		"too old":            {vectorSecret, ts, vectorSignature, body, at.Add(6 * time.Minute), integration.ErrStaleTimestamp},
		"from the future":    {vectorSecret, ts, vectorSignature, body, at.Add(-6 * time.Minute), integration.ErrStaleTimestamp},
		"no timestamp":       {vectorSecret, "", vectorSignature, body, at, integration.ErrStaleTimestamp},
		"timestamp not unix": {vectorSecret, "yesterday", vectorSignature, body, at, integration.ErrStaleTimestamp},
	} {
		t.Run(name, func(t *testing.T) {
			if err := integration.VerifySignature(tc.secret, tc.timestamp, tc.signature, tc.body, tc.now); !errors.Is(
				err, tc.want) {
				t.Fatalf("VerifySignature answered %v, want %v", err, tc.want)
			}
		})
	}
}

func TestWebhookInstallationEvents(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	store := integration.NewMemoryStore()
	in := fake.AddInstallation("Bot", []string{"tasks:read"}, nil)
	if err := store.Save(t.Context(), exchange(t, fake, in.ID)); err != nil {
		t.Fatal(err)
	}
	bs := newBot(t, fake, integration.Manifest{Name: "Bot", Scopes: []integration.Scope{integration.TasksRead}}, store)
	fake.SetWebhook(in.ID, bs.URL+integration.EventsPath)
	tasks := make(chan *integration.TaskEvent, 1)
	bs.bot.OnTaskUpdated(func(_ context.Context, e *integration.TaskEvent) error {
		tasks <- e
		return nil
	})
	deleted := make(chan string, 1)
	bs.bot.OnInstallationDeleted(func(_ context.Context, e *integration.InstallationEvent) error {
		deleted <- e.Installation.ID
		return nil
	})

	// A typed event, its changes and actor, with its client.
	task := fake.AddTask(integrationtest.NewID(), "Ship it")
	actor := &integrationtest.Actor{ID: integrationtest.NewID(), Kind: integration.ActorPerson}
	if status, err := fake.Deliver(t.Context(), in.ID,
		fake.Emit(in.ID, "task.updated", actor, task, "status")); err != nil || status != http.StatusOK {
		t.Fatalf("webhook answered %d, %v", status, err)
	}
	select {
	case e := <-tasks:
		if e.Task.Name != "Ship it" || e.Changes[0] != "status" || e.Actor.ID != actor.ID ||
			e.Client().Installation().ID != in.ID {
			t.Fatalf("unexpected event %+v", e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no task event")
	}

	// installation.deleted: handled, then the store forgets it.
	if status, err := fake.Deliver(t.Context(), in.ID, fake.Emit(in.ID, "installation.deleted", nil,
		map[string]any{"id": in.ID, "bot": in.BotID, "scopes": []string{}, "events": []string{}})); err != nil ||
		status != http.StatusOK {
		t.Fatalf("webhook answered %d, %v", status, err)
	}
	if id := <-deleted; id != in.ID {
		t.Fatalf("deleted %s", id)
	}
	eventually(t, "the installation forgotten", func() bool {
		_, err := store.Get(t.Context(), in.ID)
		return errors.Is(err, integration.ErrNoInstallation)
	})

	// Unknown now: refused.
	status, _ := fake.Deliver(t.Context(), in.ID, fake.Emit(in.ID, "task.updated", actor, task))
	if status != http.StatusUnauthorized {
		t.Fatalf("webhook of an unknown installation answered %d", status)
	}
}

func TestWebhookAnswersAfterHandlers(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	store := integration.NewMemoryStore()
	in := fake.AddInstallation("Bot", []string{"tasks:read"}, nil)
	if err := store.Save(t.Context(), exchange(t, fake, in.ID)); err != nil {
		t.Fatal(err)
	}
	bs := newBot(t, fake, integration.Manifest{Name: "Bot", Scopes: []integration.Scope{integration.TasksRead}}, store)
	fake.SetWebhook(in.ID, bs.URL+integration.EventsPath)
	calls := 0
	var answer error
	bs.bot.OnTaskUpdated(func(context.Context, *integration.TaskEvent) error {
		calls++
		return answer
	})
	task := fake.AddTask(integrationtest.NewID(), "Ship it")
	deliver := func(payload []byte, want int) {
		t.Helper()
		if status, err := fake.Deliver(t.Context(), in.ID, payload); err != nil || status != want {
			t.Fatalf("webhook answered %d, %v; want %d", status, err, want)
		}
	}

	// Asked again: 503, and the next attempt is handled.
	answer = fmt.Errorf("the tracker is down: %w", integration.ErrRetry)
	event := fake.Emit(in.ID, "task.updated", nil, task)
	deliver(event, http.StatusServiceUnavailable)
	if calls != 1 {
		t.Fatalf("handled %d times before the answer", calls)
	}
	answer = nil
	deliver(event, http.StatusOK)
	if calls != 2 {
		t.Fatalf("handled %d times, want the retry handled", calls)
	}
	// Handled: a duplicate is dropped.
	deliver(event, http.StatusOK)
	if calls != 2 {
		t.Fatalf("handled %d times, want the duplicate dropped", calls)
	}

	// Another error still answers 200: the event is not sent again.
	answer = errors.New("bad input")
	deliver(fake.Emit(in.ID, "task.updated", nil, task), http.StatusOK)
	if calls != 3 {
		t.Fatalf("handled %d times", calls)
	}
}
