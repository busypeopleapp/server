package integration_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/integrationtest"
)

// png is the start of an image, enough for the fake to take it as one.
const png = "\x89PNG\r\n\x1a\n0000"

// upload uploads a file, a text for a chat and an image without one.
func upload(t *testing.T, c *integration.Client, chat, name string) string {
	t.Helper()
	f, content := textFile(chat, name), name
	if chat == "" {
		content = png + name
		f = integration.NewFile{MimeType: "image/png", Size: int64(len(content))}
	}
	f.Name = name
	out, err := c.UploadFile(t.Context(), f, strings.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	return out.ID
}

// ids are the ids of a message's files.
func ids(m *integration.Message) []string {
	out := make([]string, len(m.Files))
	for i, f := range m.Files {
		out[i] = f.ID
	}
	return out
}

// refusedFiles checks an error refuses files, and only these.
func refusedFiles(t *testing.T, err error, want ...string) {
	t.Helper()
	apiErr, ok := errors.AsType[*integration.APIError](err)
	if !ok || !errors.Is(err, integration.ErrInvalidFile) || errors.Is(err, integration.ErrTooManyFiles) ||
		!slices.Equal(apiErr.InvalidFiles(), want) {
		t.Fatalf("answered %v, want ErrInvalidFile about %v", err, want)
	}
}

func TestMessageFiles(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	c, _ := newClient(t, fake, fileScopes)
	chat := integrationtest.NewID()
	a, b, d := upload(t, c, chat, "a"), upload(t, c, chat, "b"), upload(t, c, chat, "d")

	// Files without a text, once each.
	msg, err := c.PostMessage(t.Context(), chat, integration.NewMessage{Files: []string{a, b, a}})
	if err != nil || !slices.Equal(ids(msg), []string{a, b}) {
		t.Fatalf("PostMessage answered %+v, %v", msg, err)
	}
	if f := msg.Files[0]; f.Name != "a" || f.MimeType != "text/plain" || f.Size != 1 {
		t.Fatalf("the file is %+v", f)
	}

	for _, tc := range []struct {
		name string
		edit integration.MessageEdit
		sent string
		want []string
	}{
		{"reorder", integration.MessageEdit{Files: []string{b, a}}, `{"files":["` + b + `","` + a + `"]}`, []string{b, a}},
		{"text only keeps them", integration.MessageEdit{Body: "Notes"}, `{"body":"Notes"}`, []string{b, a}},
		{"add and remove", integration.MessageEdit{Files: []string{d, b}}, "", []string{d, b}},
		{"take one back", integration.MessageEdit{Files: []string{a}}, "", []string{a}},
		{"remove all", integration.MessageEdit{Files: []string{}}, `{"files":[]}`, []string{}},
		{"text and files", integration.MessageEdit{Body: "New", Files: []string{b}}, "", []string{b}},
	} {
		msg, err = c.EditMessage(t.Context(), chat, msg.ID, tc.edit)
		if err != nil || !slices.Equal(ids(msg), tc.want) || !slices.Equal(fake.MessageFiles(msg.ID), tc.want) {
			t.Fatalf("%s: EditMessage answered %+v, %v", tc.name, msg, err)
		}
		posted := fake.Posted()
		if last := string(posted[len(posted)-1].Body); tc.sent != "" && last != tc.sent {
			t.Fatalf("%s: sent %s, want %s", tc.name, last, tc.sent)
		}
	}
	if msg.Body != "New" {
		t.Fatalf("the text is %q", msg.Body)
	}

	// One the message shows cannot be deleted, one it no longer does can.
	apiErr, ok := errors.AsType[*integration.APIError](c.DeleteFile(t.Context(), b))
	if !ok || apiErr.Status != http.StatusConflict {
		t.Fatalf("DeleteFile answered %v, want a conflict", apiErr)
	}
	if err = c.DeleteFile(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	_, err = c.EditMessage(t.Context(), chat, msg.ID, integration.MessageEdit{Files: []string{b, a}})
	refusedFiles(t, err, a)
}

func TestMessageLeftEmpty(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	c, _ := newClient(t, fake, fileScopes)
	chat := integrationtest.NewID()
	a := upload(t, c, chat, "a")
	msg, err := c.PostMessage(t.Context(), chat, integration.NewMessage{Files: []string{a}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.EditMessage(t.Context(), chat, msg.ID, integration.MessageEdit{Files: []string{}})
	apiErr, ok := errors.AsType[*integration.APIError](err)
	if !ok || apiErr.Type != "InvalidRequest" || errors.Is(err, integration.ErrInvalidFile) {
		t.Fatalf("EditMessage answered %v, want an invalid request", err)
	}
	if got := fake.MessageFiles(msg.ID); !slices.Equal(got, []string{a}) {
		t.Fatalf("the message has the files %v", got)
	}
	if _, err = c.PostMessage(t.Context(), chat, integration.NewMessage{}); err == nil {
		t.Fatal("a message with nothing is posted")
	}
}

func TestMessageFilesRefused(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	c, in := newClient(t, fake, fileScopes)
	chat, person := integrationtest.NewID(), integrationtest.NewID()
	mine := upload(t, c, chat, "mine")
	used := upload(t, c, chat, "used")
	if _, err := c.PostMessage(t.Context(), chat, integration.NewMessage{Files: []string{used}}); err != nil {
		t.Fatal(err)
	}
	msg, err := c.PostMessage(t.Context(), chat, integration.NewMessage{Body: "Notes"})
	if err != nil {
		t.Fatal(err)
	}
	// Registered, its content never uploaded.
	var pending struct {
		ID string `json:"id"`
	}
	if err = c.Do(t.Context(), http.MethodPost, "/files", textFile(chat, "x"), &pending); err != nil {
		t.Fatal(err)
	}
	for name, file := range map[string]string{
		"another chat's":     upload(t, c, integrationtest.NewID(), "other"),
		"the workspace's":    upload(t, c, "", "image"),
		"another uploader's": fake.AddFile(person, chat, "notes.txt", "text/plain", []byte("x")),
		"another message's":  used,
		"not uploaded":       pending.ID,
		"unknown":            integrationtest.NewID(),
	} {
		t.Run(name, func(t *testing.T) {
			_, postErr := c.PostMessage(
				t.Context(),
				chat,
				integration.NewMessage{Body: "x", Files: []string{mine, file}},
			)
			refusedFiles(t, postErr, file)
			_, editErr := c.EditMessage(t.Context(), chat, msg.ID, integration.MessageEdit{
				Body: "changed", Files: []string{mine, file},
			})
			refusedFiles(t, editErr, file)
			if got := fake.MessageFiles(msg.ID); len(got) > 0 {
				t.Fatalf("the message has the files %v", got)
			}
		})
	}
	// Nothing of a refused edit is made, and the file stays usable.
	msg, err = c.EditMessage(t.Context(), chat, msg.ID, integration.MessageEdit{Files: []string{mine}})
	if err != nil || msg.Body != "Notes" || !slices.Equal(ids(msg), []string{mine}) || msg.Author != in.BotID {
		t.Fatalf("EditMessage answered %+v, %v", msg, err)
	}
}

func TestMessageFilesLimit(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	c, _ := newClient(t, fake, fileScopes)
	chat := integrationtest.NewID()
	files := []string{upload(t, c, chat, "a"), upload(t, c, chat, "b"), upload(t, c, chat, "c")}
	fake.SetFileRules(integrationtest.FileRules{MaxPerMessage: 2})

	tooMany := func(err error) {
		t.Helper()
		apiErr, ok := errors.AsType[*integration.APIError](err)
		if !ok || !errors.Is(err, integration.ErrTooManyFiles) || errors.Is(err, integration.ErrInvalidFile) ||
			apiErr.MaxFiles() != 2 {
			t.Fatalf("answered %v, want ErrTooManyFiles with 2", err)
		}
	}
	_, err := c.PostMessage(t.Context(), chat, integration.NewMessage{Files: files})
	tooMany(err)
	msg, err := c.PostMessage(t.Context(), chat, integration.NewMessage{Files: files[:2]})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.EditMessage(t.Context(), chat, msg.ID, integration.MessageEdit{Files: files})
	tooMany(err)

	// Lowered since: the message may still lose some.
	fake.SetFileRules(integrationtest.FileRules{MaxPerMessage: 1})
	if _, err = c.EditMessage(t.Context(), chat, msg.ID, integration.MessageEdit{
		Files: []string{files[1], files[0]},
	}); err != nil {
		t.Fatal(err)
	}
}

func TestPostMessageAgain(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	c, _ := newClient(t, fake, fileScopes)
	chat := integrationtest.NewID()
	a := upload(t, c, chat, "a")

	// Refused for another reason: the file is still free.
	m := integration.NewMessage{ID: integration.NewID(), Body: "Notes", Files: []string{a}}
	bad := m
	bad.Actions = []integration.Action{{}}
	if _, err := c.PostMessage(t.Context(), chat, bad); err == nil {
		t.Fatal("a button without anything is posted")
	}
	first, err := c.PostMessage(t.Context(), chat, m)
	if err != nil {
		t.Fatal(err)
	}
	// The same one again: the message stored, not a refusal of its files.
	again, err := c.PostMessage(t.Context(), chat, m)
	if err != nil || again.ID != first.ID || !again.CreatedAt.Equal(first.CreatedAt) ||
		!slices.Equal(ids(again), []string{a}) {
		t.Fatalf("PostMessage answered %+v, %v", again, err)
	}
}

func TestEditFilesOldServer(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	c, _ := newClient(t, fake, fileScopes, integration.WithHTTPClient(&http.Client{
		Transport: withoutFiles{fake.Client().Transport},
	}))
	chat := integrationtest.NewID()
	a := upload(t, c, chat, "a")
	msg, err := c.PostMessage(t.Context(), chat, integration.NewMessage{Body: "Notes"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.EditMessage(t.Context(), chat, msg.ID, integration.MessageEdit{Body: "New"}); err != nil {
		t.Fatal(err)
	}
	_, err = c.EditMessage(t.Context(), chat, msg.ID, integration.MessageEdit{Body: "New", Files: []string{a}})
	if !errors.Is(err, integration.ErrFilesNotChanged) {
		t.Fatalf("EditMessage answered %v, want ErrFilesNotChanged", err)
	}
}

func TestAPIErrorData(t *testing.T) {
	for data, want := range map[string]struct {
		files []string
		limit int
		is    error
	}{
		`{"invalid_files":["a","b"]}`: {files: []string{"a", "b"}, is: integration.ErrInvalidFile},
		`{"max_files":10}`:            {limit: 10, is: integration.ErrTooManyFiles},
		`{"max_files":0}`:             {is: integration.ErrTooManyFiles},
		`{"retry_in":3}`:              {},
		`"odd"`:                       {},
		``:                            {},
	} {
		e := &integration.APIError{Type: "InvalidRequest", Data: json.RawMessage(data)}
		if !slices.Equal(e.InvalidFiles(), want.files) || e.MaxFiles() != want.limit {
			t.Errorf("%s: %v, %d", data, e.InvalidFiles(), e.MaxFiles())
		}
		for _, target := range []error{integration.ErrInvalidFile, integration.ErrTooManyFiles} {
			if errors.Is(e, target) != (target == want.is) { //nolint:errorlint // which one it is
				t.Errorf("%s: errors.Is(%v) is %t", data, target, errors.Is(e, target))
			}
		}
	}
}
