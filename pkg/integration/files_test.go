package integration_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/integrationtest"
)

// fileScopes are the scopes of a bot that posts files.
var fileScopes = []string{"chats:write", "files:write"}

// onlyReader hides that a content can be read again.
type onlyReader struct{ io.Reader }

// slowReader waits before each read.
type slowReader struct {
	io.Reader

	wait time.Duration
}

func (r slowReader) Read(p []byte) (int, error) {
	time.Sleep(r.wait)
	return r.Reader.Read(p[:min(len(p), 4)])
}

// textFile is a text to upload in a chat.
func textFile(chat, content string) integration.NewFile {
	return integration.NewFile{Name: "notes.txt", MimeType: "text/plain", Size: int64(len(content)), Chat: chat}
}

func TestUploadFile(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	c, in := newClient(t, fake, fileScopes)
	chat := integrationtest.NewID()

	for name, content := range map[string]io.Reader{
		"bytes":  bytes.NewReader([]byte("hello")),
		"stream": onlyReader{strings.NewReader("hello")},
	} {
		f, err := c.UploadFile(t.Context(), textFile(chat, "hello"), content)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if f.ID == "" || f.Name != "notes.txt" || f.MimeType != "text/plain" || f.SizeBytes != 5 ||
			f.Uploader != in.BotID || f.CreatedAt.IsZero() {
			t.Fatalf("%s: UploadFile answered %+v", name, f)
		}
		got := fake.Files()
		if len(got) != 1 || !got[0].Ready || string(got[0].Content) != "hello" || got[0].Chat != chat {
			t.Fatalf("%s: the server has %+v", name, got)
		}
		if err = c.DeleteFile(t.Context(), f.ID); err != nil {
			t.Fatal(err)
		}
		if err = c.DeleteFile(t.Context(), f.ID); !errors.Is(err, integration.ErrNotFound) {
			t.Fatalf("DeleteFile answered %v, want ErrNotFound", err)
		}
	}

	f, err := c.UploadFile(t.Context(), textFile("", ""), nil)
	if err != nil || f.SizeBytes != 0 {
		t.Fatalf("an empty file answered %+v, %v", f, err)
	}
	other := fake.AddFile(integrationtest.NewID(), chat, "other.txt", "text/plain", []byte("x"))
	if err = c.DeleteFile(t.Context(), other); !errors.Is(err, integration.ErrNotFound) {
		t.Fatalf("deleting another's file answered %v, want ErrNotFound", err)
	}
}

// The refusals known before the content is sent never read it.
func TestUploadFileRefusedAtRegistration(t *testing.T) {
	for name, tt := range map[string]struct {
		scopes []string
		rules  integrationtest.FileRules
		file   integration.NewFile
		want   error
	}{
		"scope":      {scopes: []string{"chats:write"}, file: textFile("", "hello"), want: integration.ErrScope},
		"chat scope": {scopes: []string{"files:write"}, file: textFile("c", "hello"), want: integration.ErrScope},
		"size": {
			rules: integrationtest.FileRules{MaxSize: 4}, file: textFile("", "hello"), want: integration.ErrFileTooLarge,
		},
		"quota": {rules: integrationtest.FileRules{Quota: 4}, file: textFile("", "hello"), want: integration.ErrQuota},
		"type": {
			file: integration.NewFile{Name: "a.html", MimeType: "text/html", Size: 5}, want: integration.ErrFileType,
		},
		"storage": {
			rules: integrationtest.FileRules{NoStorage: true}, file: textFile("", "hello"), want: integration.ErrNoStorage,
		},
	} {
		t.Run(name, func(t *testing.T) {
			fake := integrationtest.NewServer()
			defer fake.Close()
			fake.SetFileRules(tt.rules)
			if tt.scopes == nil {
				tt.scopes = fileScopes
			}
			c, _ := newClient(t, fake, tt.scopes)
			content := strings.NewReader("hello")
			if _, err := c.UploadFile(t.Context(), tt.file, content); !errors.Is(err, tt.want) {
				t.Fatalf("UploadFile answered %v, want %v", err, tt.want)
			}
			if content.Len() != 5 {
				t.Error("the content was read")
			}
			if got := fake.Files(); len(got) != 0 {
				t.Errorf("the server has %+v", got)
			}
		})
	}
}

// A content refused, cut or not of its size leaves no file behind.
func TestUploadFileDeletesWhatFailed(t *testing.T) {
	broken := errors.New("broken")
	for name, tt := range map[string]struct {
		file    integration.NewFile
		content io.Reader
		want    error
	}{
		"not an image": {
			file:    integration.NewFile{Name: "a.png", MimeType: "image/png", Size: 5},
			content: strings.NewReader("hello"), want: integration.ErrFileType,
		},
		"cut halfway": {
			file:    textFile("", "hello"),
			content: io.MultiReader(strings.NewReader("he"), iotest.ErrReader(broken)), want: broken,
		},
		"too short":        {file: textFile("", "hello"), content: strings.NewReader("he")},
		"too long":         {file: textFile("", "hello"), content: strings.NewReader("hello, world")},
		"longer than none": {file: textFile("", ""), content: strings.NewReader("hello")},
	} {
		t.Run(name, func(t *testing.T) {
			fake := integrationtest.NewServer()
			defer fake.Close()
			c, _ := newClient(t, fake, fileScopes)
			_, err := c.UploadFile(t.Context(), tt.file, tt.content)
			if err == nil || tt.want != nil && !errors.Is(err, tt.want) {
				t.Fatalf("UploadFile answered %v, want %v", err, tt.want)
			}
			if got := fake.Files(); len(got) != 0 {
				t.Errorf("the server has %+v", got)
			}
		})
	}
}

func TestUploadFileCanceled(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	c, _ := newClient(t, fake, fileScopes)
	ctx, cancel := context.WithCancel(t.Context())
	content := io.MultiReader(strings.NewReader("he"), readerFunc(func([]byte) (int, error) {
		cancel()
		return 0, ctx.Err()
	}))
	if _, err := c.UploadFile(ctx, textFile("", "hello"), content); !errors.Is(err, context.Canceled) {
		t.Fatalf("UploadFile answered %v, want context.Canceled", err)
	}
	if got := fake.Files(); len(got) != 0 {
		t.Errorf("the server has %+v", got)
	}
}

// The timeout of the integration's own HTTP client does not cut an upload; its
// transport and the address check still apply.
func TestUploadFileClientTimeout(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	const timeout = 300 * time.Millisecond
	client := &http.Client{Transport: fake.Client().Transport, Timeout: timeout}
	c, _ := newClient(t, fake, fileScopes, integration.WithHTTPClient(client))
	content := strings.Repeat("abcd", 10)
	start := time.Now()
	f, err := c.UploadFile(t.Context(), textFile("", content), slowReader{strings.NewReader(content), timeout / 5})
	if err != nil || f.SizeBytes != 40 {
		t.Fatalf("UploadFile answered %+v, %v", f, err)
	}
	if took := time.Since(start); took < timeout {
		t.Fatalf("the upload took %s: it proves nothing", took)
	}
	if client.Timeout != timeout {
		t.Error("the integration's client was changed")
	}

	refused := errors.New("refused")
	allow := true
	c, _ = newClient(t, fake, fileScopes, integration.WithHTTPClient(client),
		integration.WithAddressCheck(func(netip.Addr) error {
			if allow {
				return nil
			}
			return refused
		}))
	if _, err = c.Me(t.Context()); err != nil {
		t.Fatal(err)
	}
	stop := readerFunc(func([]byte) (int, error) { return 0, io.EOF })
	fake.Client().CloseIdleConnections()
	c.HTTPClient().CloseIdleConnections()
	allow = false
	if _, err = c.UploadFile(t.Context(), textFile("", "x"), stop); !errors.Is(err, integration.ErrAddressRefused) {
		t.Fatalf("UploadFile answered %v, want ErrAddressRefused", err)
	}
}

// A call refused for its token or the rate limit is made again when the
// content can still be sent whole.
func TestUploadFileAgain(t *testing.T) {
	for name, tt := range map[string]struct {
		content io.Reader
		ok      bool
	}{
		"rewinds": {content: strings.NewReader("hello"), ok: true},
		"stream":  {content: onlyReader{strings.NewReader("hello")}},
	} {
		t.Run(name, func(t *testing.T) {
			fake := integrationtest.NewServer()
			defer fake.Close()
			// The first content call reads the body, then answers 401.
			refuse := &refuseOnce{RoundTripper: fake.Client().Transport}
			c, _ := newClient(t, fake, fileScopes, integration.WithHTTPClient(&http.Client{Transport: refuse}))
			_, err := c.UploadFile(t.Context(), textFile("", "hello"), tt.content)
			got := fake.Files()
			if tt.ok {
				if err != nil || len(got) != 1 || string(got[0].Content) != "hello" {
					t.Fatalf("UploadFile answered %v, the server has %+v", err, got)
				}
				return
			}
			if !errors.Is(err, integration.ErrUnauthorized) || len(got) != 0 {
				t.Fatalf("UploadFile answered %v, the server has %+v", err, got)
			}
		})
	}
}

// refuseOnce answers 401 to the first content, once read.
type refuseOnce struct {
	http.RoundTripper

	done bool
}

func (r *refuseOnce) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodPut || r.done {
		return r.RoundTripper.RoundTrip(req)
	}
	r.done = true
	_, _ = io.Copy(io.Discard, req.Body)
	_ = req.Body.Close()
	return &http.Response{
		StatusCode: http.StatusUnauthorized, Header: http.Header{}, Request: req,
		Body: io.NopCloser(strings.NewReader(`{"type":"BadAuthentication"}`)),
	}, nil
}

// readerFunc is a function as a reader.
type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }
