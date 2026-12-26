// Package recording records a call: a file per speaker, and a page about
// them.
package recording

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/call"
)

// livePeriod is how often the page is saved during the call: it shows as
// written live for 1 minute after each save.
const livePeriod = 20 * time.Second

// recording is a call being recorded.
type recording struct {
	call *call.Call
	dir  string
	page *integration.Page
	live *integration.LivePage

	mtx   sync.Mutex
	files []string
	errs  []error
}

// Record records a call in a directory of root until it is over: its files,
// its page, and the message to who invited the bot.
func Record(ctx context.Context, c *call.Call, root string) error {
	// Its start is in the name: a bot that comes back to a call after it
	// restarted does not write over its first files.
	r := &recording{call: c, dir: filepath.Join(root, c.Info().Call+"-"+c.Start().UTC().Format("150405"))}
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		return fmt.Errorf("failed to create the directory: %w", err)
	}
	// The audio does not wait for the page.
	var wg sync.WaitGroup
	wg.Go(r.speakers)
	err := r.open(ctx)
	if err == nil {
		r.follow(ctx)
	}
	wg.Wait()
	if err == nil {
		err = r.finish(ctx)
	}
	return errors.Join(append(r.errs, err)...)
}

// speakers records each speaker in a file of their own.
func (r *recording) speakers() {
	var wg sync.WaitGroup
	for s := range r.call.Speakers() {
		r.mtx.Lock()
		name := fmt.Sprintf("%02d-%s.ogg", len(r.files)+1, fileName(s.Name))
		r.files = append(r.files, name)
		r.mtx.Unlock()
		wg.Go(func() {
			if err := write(filepath.Join(r.dir, name), s); err != nil {
				r.mtx.Lock()
				r.errs = append(r.errs, err)
				r.mtx.Unlock()
			}
		})
	}
	wg.Wait()
}

// open creates the page in the integration's folder, for who invited the
// bot to read.
func (r *recording) open(ctx context.Context) error {
	client, info := r.call.Client(), r.call.Info()
	folder, err := client.IntegrationFolder(ctx)
	if err != nil {
		return fmt.Errorf("failed to find the folder: %w", err)
	}
	r.page, err = client.CreatePage(ctx, integration.NewPage{
		Name: "Recording of " + title(
			info,
		) + ", " + info.StartedAt.UTC().
			Format("2006-01-02 15:04 MST"),
		Folder: folder.ID,
	})
	if err != nil {
		return fmt.Errorf("failed to create the page: %w", err)
	}
	r.live = client.WriteLive(r.page.ID, 0)
	// To read only while the bot writes it live: an edit would stop it.
	return r.share(ctx, integration.LevelView)
}

// share gives who invited the bot access to the page.
func (r *recording) share(ctx context.Context, level string) error {
	by := r.call.Info().InvitedBy
	if by == nil {
		return nil
	}
	_, err := r.call.Client().SetPageAccess(ctx, r.page.ID, integration.NewPageAccess{
		Entries: []integration.PageAccessEntry{
			{Principal: integration.PrincipalUser, PrincipalID: by.User, Level: level},
		},
	})
	if err != nil {
		return fmt.Errorf("failed to share the page: %w", err)
	}
	return nil
}

// follow keeps the page up to date until the call is over.
func (r *recording) follow(ctx context.Context) {
	t := time.NewTicker(livePeriod)
	defer t.Stop()
	for {
		if err := r.live.Save(ctx, r.text("Recording...")); err != nil {
			r.call.Client().Logger().WarnContext(
				ctx,
				"failed to save the page",
				slog.String("call", r.call.Info().Call),
				slog.Any("error", err),
			)
		}
		select {
		case <-r.call.Done():
			return
		case <-t.C:
		}
	}
}

// finish ends the live writing of the page, lets who invited the bot edit
// it, and sends it to them.
func (r *recording) finish(ctx context.Context) error {
	if err := r.live.Finish(ctx, r.text("The call is over.")); err != nil {
		return fmt.Errorf("failed to save the page: %w", err)
	}
	by := r.call.Info().InvitedBy
	if by == nil {
		return nil
	}
	if err := r.share(ctx, integration.LevelEdit); err != nil {
		return err
	}
	client := r.call.Client()
	chat, err := client.OpenDirectChat(ctx, by.User)
	if err != nil {
		return fmt.Errorf("failed to open the direct chat: %w", err)
	}
	_, err = client.PostMessage(ctx, chat.ID, integration.NewMessage{
		Body: "The recording is ready: " + client.PageURL(r.page.ID),
	})
	if err != nil {
		return fmt.Errorf("failed to send the page: %w", err)
	}
	return nil
}

// text is the content of the page, in Markdown.
func (r *recording) text(state string) string {
	r.mtx.Lock()
	defer r.mtx.Unlock()
	var b strings.Builder
	b.WriteString(state)
	b.WriteString("\n\n")
	if len(r.files) == 0 {
		b.WriteString("Nobody is recorded.\n")
	}
	for _, name := range r.files {
		b.WriteString("- `")
		b.WriteString(name)
		b.WriteString("`\n")
	}
	return b.String()
}

// write writes the audio of a speaker in a file, until the call is over.
func write(path string, s *call.Speaker) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("failed to create the file of a speaker: %w", err)
	}
	return errors.Join(s.WriteOgg(f), f.Close())
}

// title is what a call is about.
func title(info integration.CallInfo) string {
	switch {
	case info.Event != nil:
		return info.Event.Title
	case info.Task != nil:
		return info.Task.Name
	case info.Chat != nil:
		return info.Chat.Name
	}
	return "a call"
}

// fileName keeps the letters and digits of a name.
func fileName(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return '-'
	}, name)
}
