package integration

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"
)

// discardTimeout is how long [Client.UploadFile] takes at most to delete a
// file whose content was not stored.
const discardTimeout = 10 * time.Second

// bodyWait is how long an answered upload waits for the HTTP client to be
// done with the content, for a transport that never closes it.
const bodyWait = 5 * time.Second

// The contents that are not what [NewFile] announced.
var (
	errContentShort = errors.New("the content is shorter than the size announced")
	errContentLong  = errors.New("the content is longer than the size announced")
	errFileSize     = errors.New("the size of a file cannot be negative")
	errNoContent    = errors.New("the file has no content to read")
	// errContentOver is a read of the content once the call is over.
	errContentOver = errors.New("the upload is over")
)

// NewFile is a file to upload.
type NewFile struct {
	// Name is its display name, 255 bytes at most.
	Name string `json:"name"`
	// MimeType is its media type, such as application/pdf. The server
	// checks an image is one.
	MimeType string `json:"mime_type"`
	// Size is the exact size of its content, in bytes.
	Size int64 `json:"size"`
	// Chat is the chat of the message it is for: only those who read that
	// chat read it. Empty, it is a file of the workspace, for a task's
	// description, a page or a comment: every member of the workspace finds
	// it in the files and reads it, even when the project or the page it is
	// in is restricted. Do not upload anything confidential that way.
	Chat string `json:"chat,omitempty"`
}

// UploadFile uploads a file (files:write, and chats:write for a chat). It
// checks the name, the media type, the size and the storage quota before
// reading content, which it streams: it never holds it whole. The errors to
// expect match [ErrScope], [ErrFileTooLarge], [ErrQuota], [ErrFileType] and
// [ErrNoStorage]: the bot may then only name the file in its text.
//
// Only ctx limits how long it takes, not the timeout of the HTTP client
// ([WithHTTPClient]).
//
// After an error, it deletes what it registered: uploading again never
// leaves two files. It makes the call again by itself as [Client.Do] does,
// if nothing was read of content yet or if it is an [io.Seeker], read again
// from where it was. It never closes content, and no longer reads it once it
// returned, but for a Read still blocked when ctx ended.
//
// The bot deletes the files it no longer uses ([Client.DeleteFile]): they
// count in the storage quota. The server deletes only those uploaded for a
// chat and in no message after a day.
func (c *Client) UploadFile(ctx context.Context, f NewFile, content io.Reader) (*File, error) {
	switch {
	case f.Size < 0:
		return nil, errFileSize
	case content == nil && f.Size > 0:
		return nil, errNoContent
	}
	var registered fileAnswer
	if err := c.Do(ctx, http.MethodPost, "/files", f, &registered); err != nil {
		return nil, err
	}
	path := "/files/" + url.PathEscape(registered.ID)
	var stored fileAnswer
	if err := c.putContent(ctx, path+"/content", newUpload(content, f.Size), &stored); err != nil {
		c.discardFile(ctx, registered.ID)
		return nil, err
	}
	return stored.file(c.in.BotID), nil
}

// DeleteFile deletes a file the bot uploaded (files:write, and chats:write for
// a chat's). It is [ErrNotFound] for another's, and a 409 for one a message
// shows: remove it from the message first ([Client.EditMessage]). Remove it
// from the descriptions, pages and comments too: they would point to nothing,
// and could not be saved again with it.
func (c *Client) DeleteFile(ctx context.Context, file string) error {
	return c.Do(ctx, http.MethodDelete, "/files/"+url.PathEscape(file), nil, nil)
}

// ImageMarkdown is the Markdown of an image, for a task's description
// ([NewTask.Description]) or a page ([PageContent]): a PNG, JPEG, GIF or WebP
// file of the workspace, uploaded without a chat, and what it shows, for who
// cannot see it. It is escaped, and between empty lines: an image is only
// shown in a paragraph of its own, so add it between two paragraphs, not
// within a sentence. Every member of the workspace can read the file
// ([NewFile.Chat]).
//
// Saving it needs files:read (files:write includes it) besides the scope of
// the task or page, but for a file the content has already. A file that cannot
// be shown is an [ErrInvalidFile]: nothing is saved. A comment takes images
// another way ([CommentBody]).
func ImageMarkdown(file, alt string) string {
	return "\n\n!" + fileLink(file, alt) + "\n\n"
}

// AttachmentMarkdown is the Markdown of a file to download, of any type, for a
// task's description or a page, with the name to show. All that
// [ImageMarkdown] says is true of it: every member of the workspace can read
// the file, even when the project or the page is restricted.
func AttachmentMarkdown(file, name string) string {
	return "\n\n" + fileLink(file, name) + "\n\n"
}

// fileAnswer is a file as the files routes give it.
type fileAnswer struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	MimeType  string    `json:"mime_type"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"created_at"`
}

// file is the file, uploaded by the bot.
func (a *fileAnswer) file(bot string) *File {
	return &File{
		ID: a.ID, Name: a.Name, MimeType: a.MimeType, SizeBytes: a.Size, Uploader: bot, CreatedAt: a.CreatedAt,
	}
}

// putContent sends the content of a file.
func (c *Client) putContent(ctx context.Context, path string, up *upload, out any) error {
	// The timeout of a client covers the whole body: only ctx limits an
	// upload. The rest is kept: transport, redirects, cookies.
	client := *c.opts.http
	client.Timeout = 0
	return c.retry(ctx, func(token string) error {
		req, err := c.request(ctx, http.MethodPut, path, token)
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/octet-stream")
		body, err := up.open()
		if err != nil {
			return err
		}
		req.Body, req.ContentLength = body, up.size
		if up.size == 0 {
			// A length of 0 with a body means an unknown one.
			req.Body = http.NoBody
		}
		err = c.answer(&client, req, path, out)
		if up.size > 0 {
			body.wait(ctx)
			if contentErr := body.failure(); err != nil && contentErr != nil {
				return fmt.Errorf("failed to read the content of a file: %w", contentErr)
			}
		}
		return err
	}, up.rewind)
}

// discardFile deletes a file whose content was not stored, even once ctx is
// over. The server deletes it after a day otherwise.
func (c *Client) discardFile(ctx context.Context, file string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), discardTimeout)
	defer cancel()
	if err := c.DeleteFile(ctx, file); err != nil && !errors.Is(err, ErrNotFound) {
		c.opts.logger.WarnContext(ctx, "failed to delete a file whose upload failed",
			slog.String("file", file), slog.Any("error", err))
	}
}

// upload is the content of a file, that several calls may send.
type upload struct {
	content io.Reader
	size    int64
	// seeker is set when content can be read again, from start.
	seeker io.Seeker
	start  int64
	last   *uploadBody
}

// fileLink is a Markdown link to a file.
func fileLink(file, label string) string {
	return "[" + escapeMarkdown(label) + "](file:" + url.PathEscape(file) + ")"
}

// escapeMarkdown writes a text on one line, without any formatting: Markdown
// takes a backslash before any ASCII punctuation.
func escapeMarkdown(text string) string {
	var b strings.Builder
	for _, r := range strings.Join(strings.Fields(text), " ") {
		if r > ' ' && r < unicode.MaxASCII && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// newUpload prepares a content.
func newUpload(content io.Reader, size int64) *upload {
	u := &upload{content: content, size: size}
	if s, ok := content.(io.Seeker); ok {
		if start, err := s.Seek(0, io.SeekCurrent); err == nil {
			u.seeker, u.start = s, start
		}
	}
	return u
}

// open gives the body of a call.
func (u *upload) open() (*uploadBody, error) {
	u.last = &uploadBody{content: u.content, left: u.size, closed: make(chan struct{})}
	if u.size > 0 || u.content == nil {
		return u.last, nil
	}
	var b [1]byte
	switch _, err := io.ReadFull(u.content, b[:]); {
	case err == nil:
		return nil, errContentLong
	case !errors.Is(err, io.EOF):
		return nil, fmt.Errorf("failed to read the content of a file: %w", err)
	}
	return u.last, nil
}

// rewind tells whether another call can send the content, whole.
func (u *upload) rewind() bool {
	if u.last == nil || !u.last.touched() {
		return true
	}
	if u.seeker == nil {
		return false
	}
	_, err := u.seeker.Seek(u.start, io.SeekStart)
	return err == nil
}

// uploadBody is the content as a request reads it: exactly the size
// announced, and never after [uploadBody.wait].
type uploadBody struct {
	content io.Reader
	once    sync.Once
	closed  chan struct{}

	mtx  sync.Mutex
	left int64
	read bool
	over bool
	err  error
}

// Read reads the content.
func (b *uploadBody) Read(p []byte) (int, error) {
	b.mtx.Lock()
	if b.over {
		b.mtx.Unlock()
		return 0, errContentOver
	}
	b.read = true
	left := b.left
	b.mtx.Unlock()
	if left == 0 {
		return 0, b.end()
	}
	if int64(len(p)) > left {
		p = p[:left]
	}
	n, err := b.content.Read(p)
	b.mtx.Lock()
	defer b.mtx.Unlock()
	b.left -= int64(n)
	switch {
	case errors.Is(err, io.EOF) && b.left > 0:
		b.err = errContentShort
	case errors.Is(err, io.EOF):
		return n, io.EOF
	case err != nil:
		b.err = err
	case n > 0 && b.left == 0:
		// The next read checks that nothing follows.
		return n, nil
	}
	return n, b.err
}

// Close ends the reading.
func (b *uploadBody) Close() error {
	b.once.Do(func() { close(b.closed) })
	return nil
}

// end checks nothing follows the size announced.
func (b *uploadBody) end() error {
	var one [1]byte
	n, err := io.ReadFull(b.content, one[:])
	b.mtx.Lock()
	defer b.mtx.Unlock()
	switch {
	case n > 0:
		b.err = errContentLong
	case !errors.Is(err, io.EOF):
		b.err = err
	default:
		return io.EOF
	}
	return b.err
}

// wait waits for the request to be done with the content, which it may still
// read once answered; it stops waiting when ctx ends.
func (b *uploadBody) wait(ctx context.Context) {
	t := time.NewTimer(bodyWait)
	defer t.Stop()
	select {
	case <-b.closed:
	case <-t.C:
	case <-ctx.Done():
	}
	b.mtx.Lock()
	defer b.mtx.Unlock()
	b.over = true
}

// touched tells whether the content was read.
func (b *uploadBody) touched() bool {
	b.mtx.Lock()
	defer b.mtx.Unlock()
	return b.read
}

// failure is what went wrong reading the content.
func (b *uploadBody) failure() error {
	b.mtx.Lock()
	defer b.mtx.Unlock()
	return b.err
}
