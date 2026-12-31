package integration_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/integrationtest"
)

func TestPages(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	in := fake.AddInstallation("Minutes", []string{"pages:write"}, nil)
	c := integration.NewClient(exchange(t, fake, in.ID), integration.WithHTTPClient(fake.Client()))
	ctx := t.Context()

	own, err := c.IntegrationFolder(ctx)
	if err != nil || own.Name != "Minutes" || own.Integration != in.ID {
		t.Fatalf("IntegrationFolder answered %+v, %v", own, err)
	}
	folder, err := c.CreateFolder(ctx, own.ID, "2027")
	if err != nil || folder.Parent != own.ID {
		t.Fatalf("CreateFolder answered %+v, %v", folder, err)
	}
	page, err := c.CreatePage(ctx, integration.NewPage{Name: "Weekly", Folder: folder.ID})
	if err != nil || page.Folder != folder.ID {
		t.Fatalf("CreatePage answered %+v, %v", page, err)
	}

	alice := fake.AddMember("Alice", "Martin")
	entry := integration.PageAccessEntry{
		Principal: integration.PrincipalUser, PrincipalID: alice, Level: integration.LevelView,
	}
	set := integration.NewPageAccess{Entries: []integration.PageAccessEntry{entry}}
	if _, err = c.SetPageAccess(ctx, page.ID, set); err != nil {
		t.Fatal(err)
	}
	if a, errAccess := c.PageAccess(ctx, page.ID); errAccess != nil || len(a.Entries) != 1 || a.Entries[0] != entry {
		t.Errorf("PageAccess answered %+v, %v", a, errAccess)
	}
	if _, err = c.SetFolderAccess(ctx, folder.ID, integration.NewPageAccess{Restricted: true}); err != nil {
		t.Fatal(err)
	}
	if a, errAccess := c.FolderAccess(ctx, folder.ID); errAccess != nil || !a.Restricted || len(a.Entries) != 0 {
		t.Errorf("FolderAccess answered %+v, %v", a, errAccess)
	}
}

func TestLivePage(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	in := fake.AddInstallation("Minutes", []string{"pages:write"}, nil)
	c := integration.NewClient(exchange(t, fake, in.ID), integration.WithHTTPClient(fake.Client()))
	ctx := t.Context()
	page, err := c.CreatePage(ctx, integration.NewPage{Name: "Weekly"})
	if err != nil {
		t.Fatal(err)
	}

	// A new page has a version, empty. Live saves keep one more; the last
	// save makes another.
	if v, errLatest := c.LatestPageVersion(ctx, page.ID); errLatest != nil || v.Version != 1 || v.Page != page.ID {
		t.Fatalf("LatestPageVersion answered %+v, %v", v, errLatest)
	}
	live := c.WriteLive(page.ID, 0)
	for _, text := range []string{"One", "One, two"} {
		if err = live.Save(ctx, text); err != nil {
			t.Fatal(err)
		}
	}
	if p := fake.Pages()[0]; !p.Live || p.Version != 2 || p.Markdown != "One, two" {
		t.Errorf("unexpected live page %+v", p)
	}
	if err = live.Finish(ctx, "One, two."); err != nil {
		t.Fatal(err)
	}
	if p := fake.Pages()[0]; p.Live || p.Version != 3 || p.Markdown != "One, two." || live.Version() != 3 {
		t.Errorf("unexpected page %+v", p)
	}

	// Someone else writes.
	fake.EditPage(page.ID, "Mine")
	if err = live.Save(ctx, "More"); !errors.Is(err, integration.ErrPageChanged) {
		t.Errorf("Save answered %v after an edit", err)
	}
	fake.SetPageEdited(page.ID, true)
	if err = c.WriteLive(page.ID, 4).Save(ctx, "More"); !errors.Is(err, integration.ErrPageLiveEdited) {
		t.Errorf("Save answered %v during an edit", err)
	}
}

// TestLivePageFromLatest writes live pages that already have a content.
func TestLivePageFromLatest(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	in := fake.AddInstallation("Minutes", []string{"pages:write"}, nil)
	c := integration.NewClient(exchange(t, fake, in.ID), integration.WithHTTPClient(fake.Client()))
	ctx := t.Context()
	template, err := c.CreatePage(ctx, integration.NewPage{Name: "Template"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.SavePage(ctx, template.ID, integration.PageContent{Markdown: "Agenda"}, 0); err != nil {
		t.Fatal(err)
	}
	page, err := c.CreatePage(ctx, integration.NewPage{Name: "Weekly", Template: template.ID})
	if err != nil {
		t.Fatal(err)
	}
	live := c.WriteLive(page.ID, 0)
	fake.EditPage(page.ID, "Mine")
	if err = live.Save(ctx, "One"); err != nil || live.Version() != 4 {
		t.Fatalf("Save answered %v, version %d", err, live.Version())
	}

	// The latest version is read once: a later edit is not written over.
	fake.EditPage(page.ID, "Mine again")
	for range 2 {
		if err = live.Save(ctx, "Two"); !errors.Is(err, integration.ErrPageChanged) {
			t.Errorf("Save answered %v after an edit", err)
		}
	}

	missing := c.WriteLive(integrationtest.NewID(), 0)
	if err = missing.Save(ctx, "One"); !errors.Is(err, integration.ErrNotFound) || missing.Version() != 0 {
		t.Errorf("Save answered %v for an unknown page", err)
	}
}

func TestDirectChat(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	in := fake.AddInstallation("Bot", []string{"chats:write"}, nil)
	c := integration.NewClient(exchange(t, fake, in.ID), integration.WithHTTPClient(fake.Client()))
	alice := fake.AddMember("Alice", "Martin")
	for range 2 {
		chat, err := c.OpenDirectChat(t.Context(), alice)
		if err != nil || chat.Kind != "direct" || chat.ID != fake.DirectChat(in.ID, alice) {
			t.Fatalf("OpenDirectChat answered %+v, %v", chat, err)
		}
	}
	if _, err := c.OpenDirectChat(t.Context(), integrationtest.NewID()); !errors.Is(err, integration.ErrNotFound) {
		t.Errorf("OpenDirectChat answered %v", err)
	}
	if _, err := c.IntegrationFolder(t.Context()); !errors.Is(err, integration.ErrScope) {
		t.Errorf("IntegrationFolder answered %v without the scope", err)
	}
}

// TestOpenTopic opens the topic of a task, and puts a form on a button there.
func TestOpenTopic(t *testing.T) {
	b := newFormBotWith(t, []string{"chats:write", "tasks:write"}, askButton(askForm()), nil)
	c, err := b.bot.Client(t.Context(), b.in)
	if err != nil {
		t.Fatal(err)
	}
	task, _ := b.fake.AddTask(integrationtest.NewID(), "Ship it")["id"].(string)
	var chat *integration.Chat
	for range 2 {
		if chat, err = c.OpenTopic(t.Context(), task); err != nil || chat.Kind != "topic" ||
			chat.Name != "#1 Ship it" || chat.ID != b.fake.Topic(task) {
			t.Fatalf("OpenTopic answered %+v, %v", chat, err)
		}
	}
	msg, err := c.PostMessage(t.Context(), chat.ID, integration.NewMessage{
		Body: "Done?", Actions: []integration.Action{askButton(askForm())},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = b.fake.OpenForm(b.in, b.alice, msg.ID, "ask"); err != nil {
		t.Errorf("the button of the topic does not open its form: %v", err)
	}
	if _, err = c.OpenTopic(t.Context(), integrationtest.NewID()); !errors.Is(err, integration.ErrNotFound) {
		t.Errorf("the topic of an unknown task answered %v", err)
	}

	b = newFormBot(t, askButton(askForm()), nil)
	if c, err = b.bot.Client(t.Context(), b.in); err != nil {
		t.Fatal(err)
	}
	if _, err = c.OpenTopic(t.Context(), task); !errors.Is(err, integration.ErrScope) {
		t.Errorf("without reading tasks, OpenTopic answered %v", err)
	}
}

func TestPageApprovedAndURL(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	bs := newBot(t, fake, integration.Manifest{
		Name: "Bot", Scopes: []integration.Scope{integration.PagesRead},
	}, integration.NewMemoryStore())
	var got *integration.PageApprovedEvent
	bs.bot.OnPageApproved(func(_ context.Context, e *integration.PageApprovedEvent) error {
		got = e
		return nil
	})
	in := fake.AddInstallation("Bot", []string{"pages:read"}, []string{"page.approved"})
	bs.setUp(t, fake, in.ID)
	fake.SetWebhook(in.ID, bs.URL+integration.EventsPath)
	payload := fake.Emit(in.ID, "page.approved", nil, map[string]any{
		"page": map[string]any{"id": "p", "name": "Contract"},
		"approval": map[string]any{
			"version": 3, "user": nil, "guest": map[string]any{"id": "g", "name": "Carol"}, "note": "Fine",
			"approved_at": time.Now(),
		},
	})
	if status, err := fake.Deliver(t.Context(), in.ID, payload); status != http.StatusOK {
		t.Fatalf("webhook answered %d, %v", status, err)
	}
	if a := got.Approval; got.Actor != nil || got.Page.Name != "Contract" || a.Version != 3 || a.User != "" ||
		a.Guest.Name != "Carol" || a.Note != "Fine" {
		t.Errorf("unexpected approval %+v", got)
	}
	if u := got.Client().PageURL("p"); u != fake.URL+"/docs/p" {
		t.Errorf("the page is at %s", u)
	}
	if u := integration.NewClient(integration.Installation{}).PageURL("p"); u != "" {
		t.Errorf("a page of an unknown workspace is at %s", u)
	}
}
