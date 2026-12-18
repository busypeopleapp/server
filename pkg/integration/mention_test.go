package integration_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/integrationtest"
)

func TestCommentDoc(t *testing.T) {
	user := "0193b8c4-0000-7000-8000-000000000001"
	got := string(integration.CommentDoc("Hi <@" + user + ">,\nsee below.\n\nDone."))
	want := `{"type":"doc","content":[` +
		`{"type":"paragraph","content":[{"type":"text","text":"Hi "},` +
		`{"type":"mention","attrs":{"id":"` + user + `","kind":"member"}},{"type":"text","text":","},` +
		`{"type":"hardBreak"},{"type":"text","text":"see below."}]},` +
		`{"type":"paragraph","content":[{"type":"text","text":"Done."}]}]}`
	if got != want {
		t.Fatalf("CommentDoc gave\n%s\nwant\n%s", got, want)
	}
	if got = string(integration.CommentDoc("")); got != `{"type":"doc","content":[{"type":"paragraph"}]}` {
		t.Fatalf("CommentDoc of nothing gave %s", got)
	}
}

func TestNewID(t *testing.T) {
	a, b := integration.NewID(), integration.NewID()
	if len(a) != 36 || a[14] != '7' || a == b || a[:8] > b[:8] {
		t.Fatalf("unexpected ids %s, %s", a, b)
	}
}

func TestMentionInTaskComment(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	store := integration.NewMemoryStore()
	in := fake.AddInstallation("Echo", []string{"tasks:write"}, []string{"bot.mentioned"})
	if err := store.Save(t.Context(), exchange(t, fake, in.ID)); err != nil {
		t.Fatal(err)
	}
	bs := newBot(t, fake, integration.Manifest{Name: "Echo", Scopes: []integration.Scope{integration.TasksWrite}},
		store)
	fake.SetWebhook(in.ID, bs.URL+integration.EventsPath)
	requests := make(chan string, 1)
	bs.bot.OnMention(func(ctx context.Context, m *integration.Mention) error {
		requests <- m.Request()
		return m.Reply(ctx, "<@"+m.Author.UserID+"> asked: "+m.Request())
	})

	alice := fake.AddMember("Alice", "Martin")
	task := fake.AddTask(integrationtest.NewID(), "Ship it")
	payload := fake.EmitTaskCommentMention(in.ID, alice, task, "<@"+in.BotID+"> link   the MR <@"+in.BotID+">")
	if status, err := fake.Deliver(t.Context(), in.ID, payload); err != nil || status != http.StatusOK {
		t.Fatalf("webhook answered %d, %v", status, err)
	}
	select {
	case r := <-requests:
		if r != "link   the MR" {
			t.Fatalf("Request gave %q", r)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no mention")
	}
	eventually(t, "the reply", func() bool { return len(fake.Posted()) == 1 })

	var e struct {
		Object struct {
			Thread string `json:"thread"`
		} `json:"object"`
	}
	_ = json.Unmarshal(payload, &e)
	p := fake.Posted()[0]
	wantPath := "/projects/" + task["project"].(string) + "/tasks/" + task["id"].(string) + "/threads/" +
		e.Object.Thread + "/comments"
	if p.Kind != "task_comment" || p.Path != wantPath {
		t.Fatalf("replied %s at %s, want %s", p.Kind, p.Path, wantPath)
	}
	var body struct {
		Content json.RawMessage `json:"content"`
	}
	_ = json.Unmarshal(p.Body, &body)
	if string(body.Content) != string(integration.CommentDoc("<@"+alice+"> asked: link   the MR")) {
		t.Fatalf("unexpected comment %s", body.Content)
	}
}
