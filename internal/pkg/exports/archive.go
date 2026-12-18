package exports

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/docexport"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

const (
	// pageSize is how many items a paged query reads at once.
	pageSize = 500
	// maxNameRunes is the longest file name kept in the archive, its
	// extension left out.
	maxNameRunes = 100
)

// item is one item of a paged query: its id, for the next page, and its
// JSON.
type item struct {
	id   types.IDV7
	data []byte
}

// section is one list of a JSON file of the archive: its items read at
// once (list) or in pages (page).
type section struct {
	key  string
	list func(ctx context.Context) ([][]byte, error)
	page func(ctx context.Context, after types.IDV7) ([]item, error)
}

// entry is a file of the archive, for its index: its path, what it holds,
// and how many items.
type entry struct {
	path  string
	about string
	count int
}

// archive writes one export's archive.
type archive struct {
	i         *Instance
	zw        *zip.Writer
	q         repository.TXQuerier
	export    Export
	workspace types.IDV7
	user      types.IDV7
	reader    users.User
	loc       i18n.Locale
	now       time.Time
	entries   []entry
	// liveEmoji are the workspace's live custom emoji by shortcode, listed
	// when a page first holds one.
	liveEmoji map[string]*emojiImage
}

// emojiImage is a custom emoji's image file, and its content once read.
type emojiImage struct {
	file  types.IDV7
	read  bool
	image docexport.Image
}

// writeArchive writes the archive of an export to w (see README.md), in
// the language of its reader.
func (i *Instance) writeArchive(ctx context.Context, w io.Writer, e Export, reader users.User) error {
	a := &archive{
		i: i, zw: zip.NewWriter(w), q: i.db.Read().GetRepository(), export: e,
		workspace: e.Workspace.IDV7, user: e.User, reader: reader, loc: reader.Locale(), now: time.Now(),
	}
	steps := []func(context.Context) error{
		a.profile, a.groups, a.projects, a.messages, a.comments, a.pages, a.tasks,
		a.calendar, a.activity, a.notifications, a.settings, a.emoji, a.uploads, a.index,
	}
	for _, step := range steps {
		if err := step(ctx); err != nil {
			return err
		}
	}
	if err := a.zw.Close(); err != nil {
		return fmt.Errorf("failed to close the archive: %w", err)
	}
	return nil
}

// profile writes profile.json.
func (a *archive) profile(ctx context.Context) error {
	data, err := a.q.SelectExportProfile(ctx, &repository.SelectExportProfileParams{
		Workspace: a.workspace, UserID: a.user,
	})
	if err != nil {
		return fmt.Errorf("failed to read the profile: %w", db.Error(err))
	}
	return a.object("profile.json", a.loc.Get("Your account, membership, names and picture"), data)
}

// groups writes groups.json.
func (a *archive) groups(ctx context.Context) error {
	return a.lists(ctx, "groups.json", a.loc.Get("The groups you are in"), section{
		key: "groups",
		list: func(ctx context.Context) ([][]byte, error) {
			return a.q.SelectExportGroups(ctx, &repository.SelectExportGroupsParams{
				Workspace: a.workspace, UserID: a.user,
			})
		},
	})
}

// projects writes projects.json.
func (a *archive) projects(ctx context.Context) error {
	return a.lists(ctx, "projects.json", a.loc.Get("The projects you are in"), section{
		key: "projects",
		list: func(ctx context.Context) ([][]byte, error) {
			return a.q.SelectExportProjects(ctx, &repository.SelectExportProjectsParams{
				Workspace: a.workspace, UserID: a.user,
			})
		},
	})
}

// messages writes messages.json: the chats they are in, their messages,
// reactions and poll votes.
func (a *archive) messages(ctx context.Context) error {
	return a.lists(
		ctx,
		"messages.json",
		a.loc.Get(
			"Your chats, messages, reactions and poll votes; messages of end-to-end encrypted chats are only on your devices",
		),
		section{key: "chats", list: func(ctx context.Context) ([][]byte, error) {
			return a.q.SelectExportChats(
				ctx,
				&repository.SelectExportChatsParams{Workspace: a.workspace, UserID: a.user},
			)
		}},
		section{key: "messages", page: func(ctx context.Context, after types.IDV7) ([]item, error) {
			rows, err := a.q.SelectExportMessages(ctx, &repository.SelectExportMessagesParams{
				Workspace: a.workspace, UserID: a.user, After: after, MaxRows: pageSize,
			})
			return items(rows, err, func(r *repository.SelectExportMessagesRow) item { return item{r.ID, r.Item} })
		}},
		section{key: "reactions", list: func(ctx context.Context) ([][]byte, error) {
			return a.q.SelectExportReactions(ctx, &repository.SelectExportReactionsParams{
				Workspace: a.workspace, UserID: a.user,
			})
		}},
		section{key: "votes", list: func(ctx context.Context) ([][]byte, error) {
			return a.q.SelectExportVotes(
				ctx,
				&repository.SelectExportVotesParams{Workspace: a.workspace, UserID: a.user},
			)
		}},
	)
}

// comments writes comments.json.
func (a *archive) comments(ctx context.Context) error {
	return a.lists(ctx, "comments.json", a.loc.Get("Your comments on pages and tasks, as text"), section{
		key: "comments",
		page: func(ctx context.Context, after types.IDV7) ([]item, error) {
			rows, err := a.q.SelectExportComments(ctx, &repository.SelectExportCommentsParams{
				Workspace: a.workspace, UserID: a.user, After: after, MaxRows: pageSize,
			})
			return items(rows, err, func(r *repository.SelectExportCommentsRow) item { return item{r.ID, r.Item} })
		},
	})
}

// tasks writes tasks.json.
func (a *archive) tasks(ctx context.Context) error {
	return a.lists(ctx, "tasks.json", a.loc.Get("The tasks you created or are assigned, descriptions as text"), section{
		key: "tasks",
		page: func(ctx context.Context, after types.IDV7) ([]item, error) {
			rows, err := a.q.SelectExportTasks(ctx, &repository.SelectExportTasksParams{
				Workspace: a.workspace, UserID: a.user, After: after, MaxRows: pageSize,
			})
			return items(rows, err, func(r *repository.SelectExportTasksRow) item { return item{r.ID, r.Item} })
		},
	})
}

// calendar writes calendar.json: their events, and their answers to
// invitations.
func (a *archive) calendar(ctx context.Context) error {
	return a.lists(ctx, "calendar.json",
		a.loc.Get("Your personal calendar's events, the events you created, your answers to invitations"),
		section{key: "events", page: func(ctx context.Context, after types.IDV7) ([]item, error) {
			rows, err := a.q.SelectExportEvents(ctx, &repository.SelectExportEventsParams{
				Workspace: a.workspace, UserID: a.user, After: after, MaxRows: pageSize,
			})
			return items(rows, err, func(r *repository.SelectExportEventsRow) item { return item{r.ID, r.Item} })
		}},
		section{key: "answers", list: func(ctx context.Context) ([][]byte, error) {
			return a.q.SelectExportAttendance(ctx, &repository.SelectExportAttendanceParams{
				Workspace: a.workspace, UserID: a.user,
			})
		}},
	)
}

// activity writes activity.json.
func (a *archive) activity(ctx context.Context) error {
	return a.lists(ctx, "activity.json", a.loc.Get("What you did in projects"), section{
		key: "activity",
		page: func(ctx context.Context, after types.IDV7) ([]item, error) {
			rows, err := a.q.SelectExportActivity(ctx, &repository.SelectExportActivityParams{
				Workspace: a.workspace, UserID: a.user, After: after, MaxRows: pageSize,
			})
			return items(rows, err, func(r *repository.SelectExportActivityRow) item { return item{r.ID, r.Item} })
		},
	})
}

// notifications writes notifications.json.
func (a *archive) notifications(ctx context.Context) error {
	return a.lists(ctx, "notifications.json", a.loc.Get("The notifications you received"), section{
		key: "notifications",
		page: func(ctx context.Context, after types.IDV7) ([]item, error) {
			rows, err := a.q.SelectExportNotifications(ctx, &repository.SelectExportNotificationsParams{
				Workspace: a.workspace, UserID: a.user, After: after, MaxRows: pageSize,
			})
			return items(rows, err, func(r *repository.SelectExportNotificationsRow) item { return item{r.ID, r.Item} })
		},
	})
}

// settings writes settings.json.
func (a *archive) settings(ctx context.Context) error {
	data, err := a.q.SelectExportSettings(ctx, &repository.SelectExportSettingsParams{
		Workspace: a.workspace, UserID: a.user,
	})
	if err != nil {
		return fmt.Errorf("failed to read the settings: %w", db.Error(err))
	}
	return a.object("settings.json", a.loc.Get("Your preferences: notifications, emails, chats, calendars"), data)
}

// emoji writes emoji.json: the custom emoji they added.
func (a *archive) emoji(ctx context.Context) error {
	return a.lists(ctx, "emoji.json", a.loc.Get("The custom emoji you added, their images under files/"), section{
		key: "emoji",
		list: func(ctx context.Context) ([][]byte, error) {
			return a.q.SelectExportEmoji(ctx, &repository.SelectExportEmojiParams{
				Workspace: a.workspace, UserID: a.user,
			})
		},
	})
}

// uploads writes the files they uploaded under files/, as uploaded.
func (a *archive) uploads(ctx context.Context) error {
	count := 0
	after := types.IDV7{}
	for {
		rows, err := a.q.SelectExportFiles(ctx, &repository.SelectExportFilesParams{
			Workspace: a.workspace, UserID: a.user, After: after, MaxRows: pageSize,
		})
		if err != nil {
			return fmt.Errorf("failed to list the files: %w", db.Error(err))
		}
		for _, row := range rows {
			if err = a.file(ctx, files.FromDB(row)); err != nil {
				return err
			}
			count++
		}
		if len(rows) < pageSize {
			break
		}
		after = rows[len(rows)-1].ID
	}
	a.entries = append(a.entries, entry{
		path: "files/", about: a.loc.Get("The files you uploaded, as uploaded, named by their id"), count: count,
	})
	return nil
}

// file writes one file under files/, stored as it is (files are mostly
// compressed already).
func (a *archive) file(ctx context.Context, f *files.File) error {
	body, err := a.i.files.GetContent(ctx, f)
	if err != nil {
		return fmt.Errorf("failed to open file %s: %w", f.ID(), err)
	}
	defer func() { _ = body.Close() }()
	w, err := a.create(fmt.Sprintf("files/%s-%s", f.ID(), safeName(f.Name())), zip.Store)
	if err != nil {
		return err
	}
	if _, err = io.Copy(w, body); err != nil {
		return fmt.Errorf("failed to copy file %s: %w", f.ID(), err)
	}
	return nil
}

// object writes a JSON file holding one object, indented.
func (a *archive) object(path, about string, data []byte) error {
	var out bytes.Buffer
	if err := json.Indent(&out, data, "", "  "); err != nil {
		return fmt.Errorf("failed to write %s: %w", path, err)
	}
	out.WriteByte('\n')
	w, err := a.create(path, zip.Deflate)
	if err != nil {
		return err
	}
	if _, err = w.Write(out.Bytes()); err != nil {
		return fmt.Errorf("failed to write %s: %w", path, err)
	}
	a.entries = append(a.entries, entry{path: path, about: about, count: -1})
	return nil
}

// lists writes a JSON file of lists, one item a line, read as it is
// written; the index counts their items together.
func (a *archive) lists(ctx context.Context, path, about string, sections ...section) error {
	w, err := a.create(path, zip.Deflate)
	if err != nil {
		return err
	}
	count := 0
	write := func(s string) error {
		_, errWrite := io.WriteString(w, s)
		return errWrite
	}
	emit := func(data []byte) error {
		sep := ",\n    "
		if count == 0 {
			sep = "\n    "
		}
		count++
		if errWrite := write(sep); errWrite != nil {
			return errWrite
		}
		_, errWrite := w.Write(data)
		return errWrite
	}
	if err = write("{"); err != nil {
		return fmt.Errorf("failed to write %s: %w", path, err)
	}
	total := 0
	for n, s := range sections {
		key, _ := json.Marshal(s.key)
		sep := ",\n  "
		if n == 0 {
			sep = "\n  "
		}
		if err = write(sep + string(key) + ": ["); err != nil {
			return fmt.Errorf("failed to write %s: %w", path, err)
		}
		count = 0
		if err = s.read(ctx, emit); err != nil {
			return fmt.Errorf("failed to write %s, %s: %w", path, s.key, err)
		}
		closing := "]"
		if count > 0 {
			closing = "\n  ]"
		}
		if err = write(closing); err != nil {
			return fmt.Errorf("failed to write %s: %w", path, err)
		}
		total += count
	}
	if err = write("\n}\n"); err != nil {
		return fmt.Errorf("failed to write %s: %w", path, err)
	}
	a.entries = append(a.entries, entry{path: path, about: about, count: total})
	return nil
}

// create starts a file of the archive.
func (a *archive) create(path string, method uint16) (io.Writer, error) {
	w, err := a.zw.CreateHeader(&zip.FileHeader{Name: path, Method: method, Modified: a.now})
	if err != nil {
		return nil, fmt.Errorf("failed to add %s to the archive: %w", path, err)
	}
	return w, nil
}

// read emits a section's items, all at once or page by page.
func (s section) read(ctx context.Context, emit func([]byte) error) error {
	if s.list != nil {
		rows, err := s.list(ctx)
		if err != nil {
			return db.Error(err)
		}
		for _, data := range rows {
			if err = emit(data); err != nil {
				return err
			}
		}
		return nil
	}
	after := types.IDV7{}
	for {
		page, err := s.page(ctx, after)
		if err != nil {
			return err
		}
		for _, it := range page {
			if err = emit(it.data); err != nil {
				return err
			}
		}
		if len(page) < pageSize {
			return nil
		}
		after = page[len(page)-1].id
	}
}

// items turns a paged query's rows into items.
func items[R any](rows []*R, err error, get func(*R) item) ([]item, error) {
	if err != nil {
		return nil, db.Error(err)
	}
	out := make([]item, 0, len(rows))
	for _, r := range rows {
		out = append(out, get(r))
	}
	return out, nil
}

// safeName is a name usable as a file name on every system: no path
// separator, reserved or control character, no leading or trailing dot
// or space, at most [maxNameRunes] runes; "untitled" when nothing is
// left.
func safeName(name string) string {
	clean := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '_'
		}
		return r
	}, name)
	if runes := []rune(clean); len(runes) > maxNameRunes {
		ext := ""
		if dot := strings.LastIndexByte(clean, '.'); dot > 0 && len(clean)-dot <= 10 {
			ext = clean[dot:]
		}
		clean = string(runes[:maxNameRunes-len([]rune(ext))]) + ext
	}
	clean = strings.Trim(clean, " .")
	if clean == "" {
		return "untitled"
	}
	return clean
}
