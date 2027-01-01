package integration_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/integrationtest"
)

// withoutFiles is a server too old to change the files of a message: they are
// not in the answer of an edit.
type withoutFiles struct{ next http.RoundTripper }

func (o withoutFiles) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := o.next.RoundTrip(r)
	if err != nil || r.Method != http.MethodPatch {
		return resp, err
	}
	defer func() { _ = resp.Body.Close() }()
	var m map[string]any
	if err = json.NewDecoder(resp.Body).Decode(&m); err != nil {
		return nil, err
	}
	delete(m, "files")
	b, err := json.Marshal(m)
	resp.Body, resp.ContentLength = io.NopCloser(bytes.NewReader(b)), int64(len(b))
	resp.Header.Del("Content-Length")
	return resp, err
}

func TestFileMarkdown(t *testing.T) {
	const id = "01a2cd39-cb9e-7ddb-9660-bf017759e686"
	for _, tc := range []struct{ got, want string }{
		{integration.ImageMarkdown(id, "A cat"), "\n\n![A cat](file:" + id + ")\n\n"},
		{integration.AttachmentMarkdown(id, "notes.pdf"), "\n\n[notes\\.pdf](file:" + id + ")\n\n"},
		{integration.ImageMarkdown(id, ""), "\n\n![](file:" + id + ")\n\n"},
		{
			integration.AttachmentMarkdown(id, "a](https://example.com)\n\n# été_1"),
			"\n\n[a\\]\\(https\\:\\/\\/example\\.com\\) \\# été\\_1](file:" + id + ")\n\n",
		},
		{integration.ImageMarkdown("a) b", "x"), "\n\n![x](file:a%29%20b)\n\n"},
	} {
		if tc.got != tc.want {
			t.Errorf("%q, want %q", tc.got, tc.want)
		}
	}
}

func TestFilesInDescriptionsAndPages(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	c, _ := newClient(t, fake, []string{"tasks:write", "pages:write", "files:write", "chats:write"})
	project := fake.AddProject("Website")
	image, chat := upload(t, c, "", "image"), integrationtest.NewID()
	text := fake.AddFile(integrationtest.NewID(), "", "notes.txt", "text/plain", []byte("x"))
	ofChat := upload(t, c, chat, "secret")

	content := "Broken page:" + integration.ImageMarkdown(image, "The [page]") +
		integration.AttachmentMarkdown(text, "notes.txt") + "Thanks"
	task, err := c.CreateTask(t.Context(), project, integration.NewTask{Name: "Fix it", Description: content})
	if err != nil {
		t.Fatal(err)
	}
	if got := fake.TaskDescription(task.ID); got != content {
		t.Fatalf("the description is %q", got)
	}

	for name, tc := range map[string]struct{ markdown, file string }{
		"an attachment as an image": {integration.ImageMarkdown(text, ""), text},
		"a chat's file":             {integration.AttachmentMarkdown(ofChat, "secret"), ofChat},
		"unknown":                   {integration.ImageMarkdown(project, ""), project},
	} {
		t.Run(name, func(t *testing.T) {
			_, taskErr := c.CreateTask(
				t.Context(),
				project,
				integration.NewTask{Name: "x", Description: "x" + tc.markdown},
			)
			refusedFiles(t, taskErr, tc.file)
			_, pageErr := c.SavePage(t.Context(), task.DescriptionDocument,
				integration.PageContent{Markdown: "x" + tc.markdown}, 0)
			refusedFiles(t, pageErr, tc.file)
		})
	}
	if n := len(fake.Tasks()); n != 1 {
		t.Fatalf("%d tasks, want 1", n)
	}

	// Within a sentence, or in code, it is only a link or a text.
	for _, markdown := range []string{
		"See [notes](file:" + ofChat + ") first", "```\n\n[notes](file:" + ofChat + ")\n\n```",
	} {
		if _, err = c.CreateTask(
			t.Context(),
			project,
			integration.NewTask{Name: "x", Description: markdown},
		); err != nil {
			t.Fatal(err)
		}
	}

	// Without files:read, the files already there stay, no other comes.
	reader, _ := newClient(t, fake, []string{"tasks:write", "pages:write"})
	page := task.DescriptionDocument
	if _, err = reader.SavePage(t.Context(), page, integration.PageContent{Markdown: content + "!"}, 0); err != nil {
		t.Fatal(err)
	}
	other := upload(t, c, "", "other")
	_, err = reader.SavePage(t.Context(), page,
		integration.PageContent{Markdown: content + integration.ImageMarkdown(other, "")}, 0)
	missesFilesRead(t, err)
	_, err = reader.CreateTask(t.Context(), project, integration.NewTask{Name: "x", Description: content})
	missesFilesRead(t, err)
}

// missesFilesRead checks an error says files:read is missing.
func missesFilesRead(t *testing.T, err error) {
	t.Helper()
	apiErr, ok := errors.AsType[*integration.APIError](err)
	if !ok || !errors.Is(err, integration.ErrScope) || apiErr.MissingScope() != "files:read" {
		t.Fatalf("answered %v, want files:read missing", err)
	}
}

// commentRoutes are the comment calls on a task or a page.
type commentRoutes struct {
	create func(c *integration.Client, thread string, in integration.CommentBody) (*integration.Comment, error)
	edit   func(c *integration.Client, comment string, in integration.CommentBody) (*integration.Comment, error)
	remove func(c *integration.Client, comment string) error
}

// onEach runs a test on the comments of a task, then of a page.
func onEach(t *testing.T, test func(t *testing.T, on commentRoutes)) {
	t.Helper()
	type body = integration.CommentBody
	project, task, page := integrationtest.NewID(), integrationtest.NewID(), integrationtest.NewID()
	t.Run("task", func(t *testing.T) {
		test(t, commentRoutes{
			create: func(c *integration.Client, thread string, in body) (*integration.Comment, error) {
				return c.CreateTaskComment(t.Context(), project, task, thread, in)
			},
			edit: func(c *integration.Client, comment string, in body) (*integration.Comment, error) {
				return c.EditTaskComment(t.Context(), project, task, comment, in)
			},
			remove: func(c *integration.Client, comment string) error {
				return c.DeleteTaskComment(t.Context(), project, task, comment)
			},
		})
	})
	t.Run("page", func(t *testing.T) {
		test(t, commentRoutes{
			create: func(c *integration.Client, thread string, in body) (*integration.Comment, error) {
				return c.CreatePageComment(t.Context(), page, thread, in)
			},
			edit: func(c *integration.Client, comment string, in body) (*integration.Comment, error) {
				return c.EditPageComment(t.Context(), page, comment, in)
			},
			remove: func(c *integration.Client, comment string) error {
				return c.DeletePageComment(t.Context(), page, comment)
			},
		})
	})
}

// commentScopes are the scopes of a bot that comments with images.
var commentScopes = []string{"tasks:write", "pages:write", "files:write", "chats:write"}

// images is a comment of images alone.
func images(files ...string) integration.CommentBody {
	var out integration.CommentBody
	for _, f := range files {
		out.Images = append(out.Images, integration.CommentImage{File: f})
	}
	return out
}

func TestCommentImages(t *testing.T) {
	onEach(t, func(t *testing.T, on commentRoutes) {
		fake := integrationtest.NewServer()
		defer fake.Close()
		c, in := newClient(t, fake, commentScopes)
		a, b := upload(t, c, "", "a"), upload(t, c, "", "b")

		first, err := on.create(c, "", integration.CommentBody{
			Text: "Look", Images: []integration.CommentImage{{File: a, Alt: "A page"}},
		})
		if err != nil || first.ID == "" || first.Author != in.BotID {
			t.Fatalf("answered %+v, %v", first, err)
		}
		want := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Look"}]},` +
			`{"type":"image","attrs":{"alt":"A page","busypeople.file":"` + a + `"}}]}`
		if got := string(first.Content); got != want {
			t.Fatalf("the content is %s, want %s", got, want)
		}

		// Images alone, in the thread.
		thread := fake.Comments()[0].Thread
		if _, err = on.create(c, thread, images(b, a)); err != nil {
			t.Fatal(err)
		}
		got := fake.Comments()
		if len(got) != 2 || got[1].Thread != thread || !slices.Equal(got[1].Images, []string{b, a}) {
			t.Fatalf("the server has %+v", got)
		}

		// An edit replaces everything.
		edited, err := on.edit(c, first.ID, integration.CommentBody{Text: "Fixed"})
		if err != nil || edited.ID != first.ID || strings.Contains(string(edited.Content), a) {
			t.Fatalf("answered %+v, %v", edited, err)
		}
		if n := len(fake.Files()); n != 2 {
			t.Fatalf("%d files, want both kept", n)
		}
	})
}

func TestCommentImagesRefused(t *testing.T) {
	onEach(t, func(t *testing.T, on commentRoutes) {
		fake := integrationtest.NewServer()
		defer fake.Close()
		c, _ := newClient(t, fake, commentScopes)
		a, other := upload(t, c, "", "a"), upload(t, c, "", "other")
		first, err := on.create(c, "", images(a))
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range []string{
			upload(t, c, integrationtest.NewID(), "a chat's"),
			fake.AddFile(integrationtest.NewID(), "", "notes.txt", "text/plain", []byte("x")),
			integrationtest.NewID(),
		} {
			_, err = on.create(c, "", images(a, file))
			refusedFiles(t, err, file)
			_, err = on.edit(c, first.ID, images(a, file))
			refusedFiles(t, err, file)
		}

		noFiles, _ := newClient(t, fake, []string{"tasks:write", "pages:write"})
		_, err = on.create(noFiles, "", images(other))
		missesFilesRead(t, err)
		if _, err = on.create(noFiles, "", integration.CommentBody{Text: "Hi"}); err != nil {
			t.Fatal(err)
		}
	})
}

func TestCommentsOfTheBot(t *testing.T) {
	onEach(t, func(t *testing.T, on commentRoutes) {
		fake := integrationtest.NewServer()
		defer fake.Close()
		c, _ := newClient(t, fake, commentScopes)
		other, _ := newClient(t, fake, commentScopes)
		first, err := on.create(c, "", integration.CommentBody{Text: "Hi"})
		if err != nil {
			t.Fatal(err)
		}
		_, err = on.edit(other, first.ID, integration.CommentBody{Text: "Mine"})
		forbidden(t, err)
		forbidden(t, on.remove(other, first.ID))
		if err = on.remove(c, first.ID); err != nil {
			t.Fatal(err)
		}
		if err = on.remove(c, first.ID); !errors.Is(err, integration.ErrNotFound) {
			t.Fatalf("answered %v, want ErrNotFound", err)
		}
		if left := fake.Comments(); len(left) != 0 {
			t.Fatalf("the server has %+v", left)
		}
	})
}

// forbidden checks an error is a 403.
func forbidden(t *testing.T, err error) {
	t.Helper()
	apiErr, ok := errors.AsType[*integration.APIError](err)
	if !ok || apiErr.Status != http.StatusForbidden || errors.Is(err, integration.ErrScope) {
		t.Fatalf("answered %v, want a refusal", err)
	}
}
