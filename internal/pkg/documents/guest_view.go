package documents

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// GuestPage is the latest saved version of a page, as someone from outside
// the workspace reads it.
type GuestPage struct {
	Name string
	// Version is the version's number; 0 before anything was saved.
	Version int32
	SavedAt time.Time
	// Content is the ProseMirror doc, without what it refers to in the
	// workspace.
	Content json.RawMessage
}

// guestAttrs are the attributes each node keeps for a guest. They are
// listed one by one, so that a node or an attribute added to the schema
// shows to guests only once someone decides it: what is not here is left
// out.
//
// What refers to the workspace (a member, a page, a task, a message, an
// event) keeps its kind only: not its identifier.
var guestAttrs = guestTable(`
text
paragraph
heading          level
blockquote
horizontalRule
bulletList
orderedList      start type
listItem
codeBlock        language title description
image            busypeople.file alt title displayWidth width height
attachment       busypeople.file display name mimeType size
table            borders title description
tableRow
tableHeader      colspan rowspan colwidth align background
tableCell        colspan rowspan colwidth align background
callout          variant emoji
details          open
detailsSummary
detailsContent
columns
column           width
taskList
taskItem         checked
tableOfContents  maxLevel
mathBlock        latex title description
mathInline       latex
diagram          kind source title description
hardBreak
messageQuote
eventCard
pageLink
widget           kind title description
mention          kind
customEmoji      shortcode
dateMention      date time zone
`)

// guestMarks are the marks a guest sees, with their attributes: all but
// the comments.
var guestMarks = guestTable(`
bold
italic
strike
underline
code
highlight  color
link       href target rel title
`)

// GuestPage reads the latest saved version of a page for someone from
// outside the workspace. It checks nothing of the reader: the guests do.
// [ErrDisabled] while the workspace does not have documents.
func (i *Instance) GuestPage(ctx context.Context, workspace, id types.IDV7) (GuestPage, error) {
	d, err := i.guestPage(ctx, workspace, id)
	if err != nil {
		return GuestPage{}, err
	}
	out := GuestPage{Name: d.Name, SavedAt: d.CreatedAt}
	versions, _, err := i.ListVersions(ctx, ListVersionsParams{Document: id, Limit: 1})
	if err != nil {
		return GuestPage{}, err
	}
	var blocks []Block
	if len(versions) > 0 {
		out.Version, out.SavedAt = versions[0].Version, versions[0].CreatedAt
		if blocks, err = i.GetVersionBlocks(ctx, versions[0].ID); err != nil {
			return GuestPage{}, err
		}
	}
	if out.Content, err = GuestContent(blocks); err != nil {
		return GuestPage{}, err
	}
	return out, nil
}

// GuestPageVersion returns the number of the latest saved version of a
// page, as [Instance.GuestPage] would.
func (i *Instance) GuestPageVersion(ctx context.Context, workspace, id types.IDV7) (int32, error) {
	if _, err := i.guestPage(ctx, workspace, id); err != nil {
		return 0, err
	}
	return i.LatestVersionNumber(ctx, id)
}

// GuestPageHasFile tells whether the latest saved version of a page shows
// a file.
func (i *Instance) GuestPageHasFile(ctx context.Context, workspace, id, file types.IDV7) (bool, error) {
	if _, err := i.guestPage(ctx, workspace, id); err != nil {
		return false, err
	}
	has, err := i.db.Read().GetRepository().SelectLatestVersionHasFile(ctx,
		&repository.SelectLatestVersionHasFileParams{Document: id, File: file})
	if err != nil {
		i.logger.Warn("failed to look for a file of a page", zap.Error(err))
		return false, db.Error(err)
	}
	return has, nil
}

// GuestContent assembles the ProseMirror doc of a version's blocks as
// guests see it: nodes keep their type, so that the page keeps its shape,
// and only the attributes and marks [guestAttrs] and [guestMarks] list.
func GuestContent(blocks []Block) (json.RawMessage, error) {
	nodes := make([]any, 0, len(blocks))
	for _, b := range blocks {
		node, err := decodeNode(b.Content)
		if err != nil {
			return nil, fmt.Errorf("failed to read block %s: %w", b.ID, err)
		}
		if shown := guestNode(node); shown != nil {
			nodes = append(nodes, shown)
		}
	}
	content, err := json.Marshal(map[string]any{keyType: nodeDoc, keyContent: nodes})
	if err != nil {
		return nil, fmt.Errorf("failed to encode a page: %w", err)
	}
	return content, nil
}

// guestPage loads a page that guests may be shown.
func (i *Instance) guestPage(ctx context.Context, workspace, id types.IDV7) (Document, error) {
	if err := i.RequireEnabled(ctx, workspace); err != nil {
		return Document{}, err
	}
	d, err := i.Get(ctx, id)
	if err != nil {
		return Document{}, err
	}
	if d.Workspace != workspace || !d.IsPage() || d.TrashedAt != nil {
		return Document{}, ErrNoSuchDocument
	}
	return d, nil
}

// guestNode rebuilds a node with what guests may see of it, nil for a type
// that is not listed: what is not known is not copied.
func guestNode(node map[string]any) map[string]any {
	typ, _ := node[keyType].(string)
	keys, listed := guestAttrs[typ]
	if !listed {
		return nil
	}
	out := map[string]any{keyType: typ}
	if typ == nodeText {
		out[nodeText] = node[nodeText]
		if marks := guestNodeMarks(node); len(marks) > 0 {
			out[keyMarks] = marks
		}
		return out
	}
	from, _ := node[keyAttrs].(map[string]any)
	attrs := pick(from, keys)
	if id, has := from[BlockIDAttr]; has {
		attrs[BlockIDAttr] = id
	}
	if typ == nodeWidget {
		attrs["config"] = map[string]any{}
	}
	if len(attrs) > 0 {
		out[keyAttrs] = attrs
	}
	if children, has := node[keyContent].([]any); has {
		shown := make([]any, 0, len(children))
		for _, raw := range children {
			child, _ := raw.(map[string]any)
			if c := guestNode(child); c != nil {
				shown = append(shown, c)
			}
		}
		out[keyContent] = shown
	}
	return out
}

// guestNodeMarks are the marks of a text a guest sees.
func guestNodeMarks(node map[string]any) []any {
	marks, _ := node[keyMarks].([]any)
	out := make([]any, 0, len(marks))
	for _, raw := range marks {
		mark, _ := raw.(map[string]any)
		typ, _ := mark[keyType].(string)
		keys, listed := guestMarks[typ]
		if !listed {
			continue
		}
		shown := map[string]any{keyType: typ}
		from, _ := mark[keyAttrs].(map[string]any)
		if attrs := pick(from, keys); len(attrs) > 0 {
			shown[keyAttrs] = attrs
		}
		out = append(out, shown)
	}
	return out
}

// pick copies some keys of a map, those it has.
func pick(from map[string]any, keys []string) map[string]any {
	out := make(map[string]any, len(keys))
	for _, k := range keys {
		if v, has := from[k]; has {
			out[k] = v
		}
	}
	return out
}

// guestTable reads a table of types, one a line, each with the attributes
// it keeps.
func guestTable(table string) map[string][]string {
	out := map[string][]string{}
	for line := range strings.Lines(table) {
		if fields := strings.Fields(line); len(fields) > 0 {
			out[fields[0]] = fields[1:]
		}
	}
	return out
}
