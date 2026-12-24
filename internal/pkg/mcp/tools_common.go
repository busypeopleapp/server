package mcp

import (
	"context"
	"strings"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// Tool inputs and outputs carry ids as strings: their schemas are inferred
// from the Go types, and [types.IDV7] would read as an object.

const (
	// DefaultLimit is how many items a list tool returns when not told.
	DefaultLimit = 20
	// MaxLimit is the most items a list tool returns at once.
	MaxLimit = 100
)

// PlanningGuide tells apps a reminder from an event and a task, in the
// server instructions.
const PlanningGuide = "Pick the right tool for something to do later: create_reminder to be notified of it " +
	"(\"remind me on Monday to...\"), for the user alone; create_event for a meeting, or time to block in a " +
	"calendar; create_task for work to assign and follow in a project."

// MarkdownGuide tells apps the Markdown that task descriptions and pages
// take, in the server instructions, so they write rich content.
const MarkdownGuide = "Task descriptions and pages (documents) are rich Markdown, read and written by " +
	"get_task, create_task, update_task, get_document, create_document and update_document. Write " +
	"structured content, " +
	"not plain text: it renders as a rich document in BusyPeople. Besides CommonMark, they take:\n" +
	"- headings (#, ##, ###; deeper ones become ###), **bold**, *italic*, ~~strike~~, " +
	"==highlight==, <u>underline</u>, `code` and links; `code` takes no other style: inside bold or " +
	"italic it stays code alone, inside a link it stays a plain link;\n" +
	"- bullet and numbered lists, and checklists (- [ ] to do, - [x] done);\n" +
	"- a checklist item linked to a task, its done state following the task's completion: " +
	"{task=<id>} (or {task=#123}) at the end of its first line, after a space (- [ ] Write the notes " +
	"{task=#124}); an unknown task is dropped, the item stays; \\{task=...} is plain text;\n" +
	"- tables (GitHub syntax, <br> for a line break in a cell), quotes and rules (---);\n" +
	"- code blocks with a language (```go);\n" +
	"- Mermaid diagrams, in a ```mermaid fence (flowcharts, sequence, gantt, state, class, " +
	"ER diagrams...);\n" +
	"- callouts: a quote whose first line is [!INFO], [!TIP], [!WARNING], [!DANGER], " +
	"[!SUCCESS] or [!NEUTRAL] (GitHub's [!NOTE], [!IMPORTANT] and [!CAUTION] work too);\n" +
	"- collapsible sections: <details><summary>Title</summary> then Markdown, then </details>;\n" +
	"- [TOC] alone on a line for a table of contents;\n" +
	"- math: LaTeX between $$ lines for a block, or $x^2$ inline (no space inside the dollars);\n" +
	"- the workspace's custom emoji as :shortcode: (list_emoji lists them), not right after a letter or digit;\n" +
	"- images and attached files of the workspace: upload the file first with upload_file (5 MiB at " +
	"most, its content in base64) or create_upload (larger files, sent with an HTTP PUT), then write the " +
	"Markdown it returns alone in its paragraph: ![alt](file:<id> \"title\") for an image (PNG, JPEG, GIF " +
	"or WebP), its display width in pixels after it if wanted (![alt](file:<id>){width=320}), and " +
	"[name](file:<id>) for an attachment; reads give them back as x-busypeople:file:... links, written back " +
	"as they are. Comments take images, not attachments. A file that is not a ready file of the workspace " +
	"is refused with an error naming it;\n" +
	"- a bold paragraph right before a diagram, table or image becomes its title.\n" +
	"Raw HTML other than the above is dropped, and images from other sites are kept as links."

// UserRef designates a user.
type UserRef struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email,omitempty"`
}

// page bounds a list: limit defaults to [DefaultLimit] and is at most
// [MaxLimit], offset is at least 0.
func page(limit, offset int) (int32, int32) {
	switch {
	case limit <= 0:
		limit = DefaultLimit
	case limit > MaxLimit:
		limit = MaxLimit
	}
	return int32(limit), int32(max(offset, 0))
}

// parseID reads the id an app gave as field.
func parseID(field, s string) (types.IDV7, error) {
	id, err := types.NewIDV7(strings.TrimSpace(s))
	if err != nil {
		return types.IDV7{}, Invalid("%s is not a valid id: %q", field, s)
	}
	return id, nil
}

// parseOptionalID reads an optional id: nil when empty.
func parseOptionalID(field, s string) (*types.IDV7, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil //nolint:nilnil // no id given is no error
	}
	id, err := parseID(field, s)
	if err != nil {
		return nil, err
	}
	return &id, nil
}

// parseIDs reads a list of ids.
func parseIDs(field string, ss []string) ([]types.IDV7, error) {
	ids := make([]types.IDV7, 0, len(ss))
	for _, s := range ss {
		id, err := parseID(field, s)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// parseTime reads a date and time (RFC 3339), or a date alone (the start
// of that day in UTC).
func parseTime(field, s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	if t, err := time.Parse(time.DateOnly, s); err == nil {
		return t, nil
	}
	return time.Time{}, Invalid("%s is not a date and time like 2026-03-01T14:00:00+01:00: %q", field, s)
}

// parseOptionalTime reads an optional date and time: nil when empty.
func parseOptionalTime(field, s string) (*time.Time, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil //nolint:nilnil // no time given is no error
	}
	t, err := parseTime(field, s)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// nullID writes an optional id: empty when null.
func nullID(id types.NullIDV7) string {
	if !id.Valid {
		return ""
	}
	return id.IDV7.String()
}

// ptrID writes an optional id: empty when nil.
func ptrID(id *types.IDV7) string {
	if id == nil {
		return ""
	}
	return id.String()
}

// useNicknames tells whether a workspace names its members by their
// nicknames, as by default when the setting cannot be read.
func (h *Handler) useNicknames(ctx context.Context, workspace types.IDV7) bool {
	used, err := h.workspaceSettings.Bool(ctx, workspace, workspacesettings.UseNicknames)
	if err != nil {
		h.logger.Warn("failed to read whether the workspace uses nicknames", zap.Error(err))
		return true
	}
	return used
}

// people names users for a tool call, each looked up once.
type people struct {
	h         *Handler
	c         *Caller
	nicknames bool
	known     map[types.IDV7]UserRef
}

// newPeople starts naming users for a call.
func (h *Handler) newPeople(ctx context.Context, c *Caller) *people {
	return &people{h: h, c: c, nicknames: h.useNicknames(ctx, c.Workspace.ID()), known: map[types.IDV7]UserRef{}}
}

// ref names a user; a user who cannot be read keeps only their id.
func (p *people) ref(ctx context.Context, id types.IDV7) UserRef {
	if r, ok := p.known[id]; ok {
		return r
	}
	r := UserRef{ID: id.String()}
	u, err := p.h.users.Get(ctx, id)
	if err == nil {
		r.Email = u.Email()
		r.Name = u.Email()
		if names, nerr := u.GetNames(ctx, p.c.Workspace.NullID()); nerr == nil {
			r.Name = names.DisplayName(u.Email(), p.nicknames)
		}
	}
	p.known[id] = r
	return r
}

// refPtr names an optional user.
func (p *people) refPtr(ctx context.Context, id *types.IDV7) *UserRef {
	if id == nil {
		return nil
	}
	r := p.ref(ctx, *id)
	return &r
}

// refNull names an optional user.
func (p *people) refNull(ctx context.Context, id types.NullIDV7) *UserRef {
	if !id.Valid {
		return nil
	}
	r := p.ref(ctx, id.IDV7)
	return &r
}

// appName is the name of the AI app a content was written with; empty when
// a member wrote it in BusyPeople.
func appName(m *viaapp.Mark) string {
	if m == nil {
		return ""
	}
	return m.Name
}
