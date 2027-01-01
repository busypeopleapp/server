package documents

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// BlockMarkdown renders a top-level ProseMirror node (one
// `documents_blocks` row) to its Markdown equivalent. Used both for
// the row's `text_content` column and for the version diff's
// `from` / `to` text — keeping the two derivations in lock-step.
//
// The renderer covers every node and mark of the schema: CommonMark and
// GFM where they have a syntax (tables, to-dos, alerts for callouts,
// `<u>` for underline, `==` for highlight), and links for what a node
// references (a file, member, group, page, task, project, message or
// event), short ones here (`page:<id>`), and full ones from
// [BlockMarkdownLinks] (see [LinkBase]). Unknown
// node types degrade to their inline text content; unknown marks are
// ignored. Malformed JSON yields an empty string — the caller treats
// that as "no text content" rather than failing the whole save.
func BlockMarkdown(content json.RawMessage) string {
	return BlockMarkdownLinks(content, LinkBase{})
}

// BlockMarkdownLinks is [BlockMarkdown], its BusyPeople links written
// under links (see [LinkBase]).
func BlockMarkdownLinks(content json.RawMessage, links LinkBase) string {
	if len(content) == 0 {
		return ""
	}
	var n proseMirrorNode
	if err := json.Unmarshal(content, &n); err != nil {
		return ""
	}
	var b strings.Builder
	mdRenderer{links: links}.renderBlock(&n, &b, 0)
	return strings.TrimRight(b.String(), "\n")
}

// proseMirrorNode is the minimal envelope the markdown renderer reads
// off a top-level block's JSON. Only the fields it consumes are
// captured; the rest of the node is preserved in the stored
// `documents_blocks.content` column verbatim.
type proseMirrorNode struct {
	Type    string                     `json:"type"`
	Attrs   map[string]json.RawMessage `json:"attrs,omitempty"`
	Content []*proseMirrorNode         `json:"content,omitempty"`
	Text    string                     `json:"text,omitempty"`
	Marks   []proseMirrorMark          `json:"marks,omitempty"`
}

// proseMirrorMark is the minimal envelope for an inline mark applied
// to a text node.
type proseMirrorMark struct {
	Type  string                     `json:"type"`
	Attrs map[string]json.RawMessage `json:"attrs,omitempty"`
}

const (
	nodeText           = "text"
	nodeParagraph      = "paragraph"
	nodeHeading        = "heading"
	nodeBlockquote     = "blockquote"
	nodeBulletList     = "bulletList"
	nodeOrderedList    = "orderedList"
	nodeListItem       = "listItem"
	nodeCodeBlock      = "codeBlock"
	nodeMathBlock      = "mathBlock"
	nodeDiagram        = "diagram"
	nodeHardBreak      = "hardBreak"
	nodeHorizontalRule = "horizontalRule"
	nodeImage          = "image"
	nodeAttachment     = "attachment"

	markBold      = "bold"
	markItalic    = "italic"
	markCode      = "code"
	markStrike    = "strike"
	markLink      = "link"
	markComment   = "comment"
	markUnderline = "underline"
	markHighlight = "highlight"

	nodeColumn         = "column"
	nodeColumns        = "columns"
	nodeDetailsSummary = "detailsSummary"
	nodeDetailsContent = "detailsContent"
	nodeMention        = "mention"
	nodeDateMention    = "dateMention"
	nodeCustomEmoji    = "customEmoji"
	nodeTaskItem       = "taskItem"
	nodeMessageQuote   = "messageQuote"
	nodeEventCard      = "eventCard"
	nodePageLink       = "pageLink"
	nodeWidget         = "widget"

	// keyMarks, keyKind and keyTitle are the keys of a text's marks, of the
	// kind attributes and of the title attributes.
	keyMarks = "marks"
	keyKind  = "kind"
	keyTitle = "title"
	// keyDescription is the key of the description attributes.
	keyDescription = "description"
	// attrShortcode is the attribute of a custom emoji's shortcode.
	attrShortcode = "shortcode"
)

// captionedNodes are the blocks with an optional title and description
// (see captioned in the schema).
var captionedNodes = map[string]bool{
	nodeCodeBlock: true, nodeMathBlock: true, nodeTable: true, nodeDiagram: true, nodeWidget: true,
}

// renderBlock writes the markdown for a single (potentially nested)
// node to `b`. `listDepth` is the nesting level of an enclosing list,
// used to indent nested list content with two spaces per level.
func (r mdRenderer) renderBlock(n *proseMirrorNode, b *strings.Builder, listDepth int) {
	if n == nil {
		return
	}
	if !captionedNodes[n.Type] {
		r.renderBlockBody(n, b, listDepth)
		return
	}
	if title := attrString(n.Attrs, keyTitle); title != "" {
		writeAll(b, "**", title, "**\n\n")
	}
	r.renderBlockBody(n, b, listDepth)
	if description := attrString(n.Attrs, keyDescription); description != "" {
		writeAll(b, "\n\n", description)
	}
}

// renderBlockBody writes a block without its title and description.
func (r mdRenderer) renderBlockBody(n *proseMirrorNode, b *strings.Builder, listDepth int) {
	switch n.Type {
	case nodeText:
		b.WriteString(applyMarks(n.Text, n.Marks))
	case nodeParagraph:
		r.renderInline(n.Content, b)
	case nodeHeading:
		level := min(6, max(1, attrInt(n.Attrs, "level", 1)))
		b.WriteString(strings.Repeat("#", level))
		b.WriteByte(' ')
		r.renderInline(n.Content, b)
	case nodeBlockquote:
		r.renderBlockquote(n.Content, b, listDepth)
	case nodeBulletList:
		r.renderList(n.Content, b, listDepth, func(int) string { return "-" })
	case nodeOrderedList:
		start := attrInt(n.Attrs, "start", 1)
		r.renderList(n.Content, b, listDepth, func(i int) string { return strconv.Itoa(start+i) + "." })
	case nodeListItem:
		// Defensive: a top-level listItem is unusual but render it as
		// an unmarked block of its inner content.
		r.renderChildren(n.Content, b, listDepth)
	case nodeCodeBlock:
		lang := attrString(n.Attrs, "language")
		b.WriteString("```")
		b.WriteString(lang)
		b.WriteByte('\n')
		for _, c := range n.Content {
			b.WriteString(c.Text)
		}
		b.WriteString("\n```")
	case nodeHardBreak:
		b.WriteByte('\n')
	case nodeHorizontalRule:
		b.WriteString("---")
	case nodeImage:
		r.renderImage(n.Attrs, b)
	case nodeAttachment:
		writeAll(b, "[", fileLabel(n.Attrs, attrName), "](", r.fileURI(n.Attrs), ")")
	default:
		r.renderRichBlock(n, b, listDepth)
	}
}

// renderRichBlock writes the blocks beyond CommonMark: to-do lists, GFM
// tables, callouts as alerts, details, columns, math, diagrams, and the
// embeds as links under their kind's scheme. Unknown nodes degrade to
// their inline text.
func (r mdRenderer) renderRichBlock(n *proseMirrorNode, b *strings.Builder, listDepth int) {
	switch n.Type {
	case "taskList":
		r.renderTaskList(n.Content, b, listDepth)
	case nodeTable:
		r.renderTable(n.Content, b)
	case "callout":
		r.renderCallout(n, b, listDepth)
	case "details":
		r.renderDetails(n, b, listDepth)
	case nodeColumns, nodeColumn, nodeDetailsContent:
		r.renderChildren(n.Content, b, listDepth)
	case "tableOfContents":
		b.WriteString("[TOC]")
	case nodeMathBlock:
		writeAll(b, "$$\n", attrString(n.Attrs, "latex"), "\n$$")
	case nodeDiagram:
		writeAll(b, "```mermaid\n", attrString(n.Attrs, "source"), "\n```")
	case nodeMessageQuote:
		writeAll(b, "[message](", r.links.link(ReferenceMessage, attrString(n.Attrs, "message")), ")")
	case nodeEventCard:
		target := attrString(n.Attrs, "event")
		if occurrence := attrString(n.Attrs, "occurrence"); occurrence != "" {
			target += "/" + occurrence
		}
		writeAll(b, "[event](", r.links.link(ReferenceEvent, target), ")")
	case nodePageLink:
		writeAll(b, "[#page](", r.links.link(ReferencePage, attrString(n.Attrs, "document")), ")")
	case nodeWidget:
		kind := attrString(n.Attrs, keyKind)
		scheme, _, _ := strings.Cut(kind, ".")
		writeAll(b, "[", kind, "](", r.links.link(ReferenceKind(scheme), attrString(n.Attrs, "target")), ")")
	default:
		r.renderInline(n.Content, b)
	}
}

// renderTable writes a GFM table, its first row as the header; a cell's
// blocks are joined with <br>.
func (r mdRenderer) renderTable(rows []*proseMirrorNode, b *strings.Builder) {
	for i, row := range rows {
		if i > 0 {
			b.WriteByte('\n')
		}
		cells := make([]string, 0, len(row.Content))
		for _, cell := range row.Content {
			var inner strings.Builder
			r.renderChildren(cell.Content, &inner, 0)
			text := strings.ReplaceAll(strings.TrimSpace(inner.String()), "\n", "<br>")
			cells = append(cells, strings.ReplaceAll(text, "|", "\\|"))
		}
		writeAll(b, "| ", strings.Join(cells, " | "), " |")
		if i == 0 {
			writeAll(b, "\n|", strings.Repeat(" --- |", len(cells)))
		}
	}
}

// renderCallout writes a callout as a GitHub-style alert quote.
func (r mdRenderer) renderCallout(n *proseMirrorNode, b *strings.Builder, listDepth int) {
	head := "[!" + strings.ToUpper(attrString(n.Attrs, "variant")) + "]"
	if emoji := attrString(n.Attrs, "emoji"); emoji != "" {
		head += " " + emoji
	}
	var inner strings.Builder
	r.renderStack(n.Content, &inner, listDepth)
	writeAll(b, "> ", head, "\n")
	quoteLines(strings.TrimRight(inner.String(), "\n"), b)
}

// renderDetails writes a toggle as an HTML details element.
func (r mdRenderer) renderDetails(n *proseMirrorNode, b *strings.Builder, listDepth int) {
	b.WriteString("<details>")
	for _, part := range n.Content {
		if part.Type == nodeDetailsSummary {
			var summary strings.Builder
			r.renderInline(part.Content, &summary)
			writeAll(b, "\n<summary>", summary.String(), "</summary>\n")
			continue
		}
		b.WriteByte('\n')
		if part.Type == nodeDetailsContent {
			r.renderStack(part.Content, b, listDepth)
		} else {
			r.renderBlock(part, b, listDepth)
		}
		b.WriteByte('\n')
	}
	b.WriteString("\n</details>")
}

// renderChildren is used by node types that don't impose any markdown
// formatting of their own (e.g. a bare listItem) — emit each child as
// its own block, separated by single newlines.
func (r mdRenderer) renderChildren(children []*proseMirrorNode, b *strings.Builder, listDepth int) {
	for i, c := range children {
		if i > 0 {
			b.WriteByte('\n')
		}
		r.renderBlock(c, b, listDepth)
	}
}

// renderInline emits inline-level content: text leaves with their
// marks, and inline hardBreaks as Markdown line breaks (`  \n`).
// Other node types degrade to recursing on their `content` for
// best-effort text extraction.
func (r mdRenderer) renderInline(nodes []*proseMirrorNode, b *strings.Builder) {
	for _, c := range nodes {
		if c == nil {
			continue
		}
		switch c.Type {
		case nodeText:
			b.WriteString(applyMarks(c.Text, c.Marks))
		case nodeHardBreak:
			b.WriteString("  \n")
		case nodeMention:
			kind := attrString(c.Attrs, keyKind)
			if r.chatMentions && ReferenceKind(kind) == ReferenceMember {
				writeAll(b, "<@", attrString(c.Attrs, "id"), ">")
				continue
			}
			writeAll(
				b,
				"[",
				mentionTriggers[kind],
				kind,
				"](",
				r.links.link(ReferenceKind(kind), attrString(c.Attrs, "id")),
				")",
			)
		case nodeDateMention:
			b.WriteString(strings.Join(slices.DeleteFunc([]string{
				attrString(c.Attrs, "date"), attrString(c.Attrs, "time"), attrString(c.Attrs, "zone"),
			}, func(v string) bool { return v == "" }), " "))
		case nodeCustomEmoji:
			writeAll(b, ":", attrString(c.Attrs, attrShortcode), ":")
		case "mathInline":
			writeAll(b, "$", attrString(c.Attrs, "latex"), "$")
		default:
			r.renderInline(c.Content, b)
		}
	}
}

// renderStack writes blocks one after the other, a blank line between
// two, so that each reads back as its own block.
func (r mdRenderer) renderStack(children []*proseMirrorNode, b *strings.Builder, listDepth int) {
	for i, c := range children {
		if i > 0 {
			b.WriteString("\n\n")
		}
		r.renderBlock(c, b, listDepth)
	}
}

// renderBlockquote prefixes every line of the rendered inner content
// with `> `, matching CommonMark blockquote syntax.
func (r mdRenderer) renderBlockquote(children []*proseMirrorNode, b *strings.Builder, listDepth int) {
	var inner strings.Builder
	r.renderStack(children, &inner, listDepth)
	quoteLines(strings.TrimRight(inner.String(), "\n"), b)
}

// quoteLines writes text as quoted lines: `> ` before each, a lone `>` for
// an empty one.
func quoteLines(text string, b *strings.Builder) {
	for i, line := range strings.Split(text, "\n") {
		if i > 0 {
			b.WriteByte('\n')
		}
		if line == "" {
			b.WriteByte('>')
			continue
		}
		writeAll(b, "> ", line)
	}
}

// renderList walks `items` (expected to be a slice of listItem nodes)
// and emits one list line per item, with continuation lines indented
// under the marker. `marker(i)` returns the per-index marker string
// (e.g. `"-"` for bullets, `"1."`, `"2."` ... for ordered lists).
func (r mdRenderer) renderList(items []*proseMirrorNode, b *strings.Builder, depth int, marker func(int) string) {
	for i, item := range items {
		if i > 0 {
			b.WriteByte('\n')
		}
		r.renderListItem(item, b, marker(i), depth)
	}
}

// renderTaskList writes a to-do list: a GFM task list, each linked to-do
// ending its first line with `{task=<id>}` (see [todoFirstLine]).
func (r mdRenderer) renderTaskList(items []*proseMirrorNode, b *strings.Builder, depth int) {
	for i, item := range items {
		if i > 0 {
			b.WriteByte('\n')
		}
		marker := "- [ ]"
		if attrBool(item.Attrs, "checked") {
			marker = "- [x]"
		}
		task := attrString(item.Attrs, "task")
		r.renderListItemFirstLine(item, b, marker, depth, func(line string) string { return todoFirstLine(line, task) })
	}
}

func (r mdRenderer) renderListItem(item *proseMirrorNode, b *strings.Builder, marker string, depth int) {
	r.renderListItemFirstLine(item, b, marker, depth, nil)
}

// renderListItemFirstLine writes a list item, its first line through
// first when set.
func (r mdRenderer) renderListItemFirstLine(
	item *proseMirrorNode,
	b *strings.Builder,
	marker string,
	depth int,
	first func(string) string,
) {
	indent := strings.Repeat("  ", depth)
	var inner strings.Builder
	for i, c := range item.Content {
		if i > 0 {
			inner.WriteByte('\n')
		}
		r.renderBlock(c, &inner, depth+1)
	}
	text := strings.TrimRight(inner.String(), "\n")
	lines := strings.Split(text, "\n")
	pad := strings.Repeat(" ", len(marker)+1)
	if first != nil {
		lines[0] = first(lines[0])
	}
	for i, line := range lines {
		if i == 0 {
			b.WriteString(indent)
			b.WriteString(marker)
			b.WriteByte(' ')
			b.WriteString(line)
			continue
		}
		b.WriteByte('\n')
		b.WriteString(indent)
		b.WriteString(pad)
		b.WriteString(line)
	}
}

// todoTaskLink matches a task link ending a to-do's first line,
// `{task=<id or #number>}`, escaped (`\{task=...}`, plain text) or not.
var todoTaskLink = regexp.MustCompile(`(\\?)\{task=([^{}\s]+)\}$`)

// todoFirstLine is the first line of a to-do: its text, escaped when it
// already ends like a task link, then ` {task=<id>}` for a linked one,
// before the trailing spaces of a hard break.
func todoFirstLine(line, task string) string {
	text := strings.TrimRight(line, " ")
	trail := line[len(text):]
	if m := todoTaskLink.FindStringSubmatchIndex(text); m != nil && m[3] == m[2] {
		text = text[:m[0]] + `\` + text[m[0]:]
	}
	if task != "" {
		if text != "" {
			text += " "
		}
		text += "{task=" + task + "}"
	}
	return text + trail
}

// renderImage emits `![alt](file:<id> "title")`, the title only when
// set, then `{width=N}` for a display width when the links ask for it
// ([LinkBase.ImageWidths]). Alt and title are part of the rendition so
// that editing them is seen as a change to the block.
func (r mdRenderer) renderImage(attrs map[string]json.RawMessage, b *strings.Builder) {
	writeAll(b, "![", fileLabel(attrs, "alt"), "](", r.fileURI(attrs))
	if title := attrString(attrs, keyTitle); title != "" {
		writeAll(b, " ", strconv.Quote(title))
	}
	b.WriteByte(')')
	if !r.links.ImageWidths {
		return
	}
	var width int64
	if err := json.Unmarshal(attrs[attrDisplayWidth], &width); err == nil && width > 0 {
		writeAll(b, "{width=", strconv.FormatInt(width, 10), "}")
	}
}

// fileLabelEscaper escapes what would end or change the label of a file.
var fileLabelEscaper = strings.NewReplacer(
	`\`, `\\`, `[`, `\[`, `]`, `\]`, `*`, `\*`, "`", "\\`", `$`, `\$`, `<`, `\<`, "\n", " ",
)

// fileLabel is the name or the alternative text of a file block, as the label
// of its link.
func fileLabel(attrs map[string]json.RawMessage, key string) string {
	return fileLabelEscaper.Replace(attrString(attrs, key))
}

// fileURI is the link target of a file block: a link to its file.
func (r mdRenderer) fileURI(attrs map[string]json.RawMessage) string {
	return r.links.link(schemeFile, attrString(attrs, BlockFileAttr))
}

// applyMarks wraps `text` in the Markdown syntax matching the supplied
// inline marks. Marks compose from outer to inner in array order, so
// `[bold, italic]` produces `**_text_**`. Unknown marks are skipped.
func applyMarks(text string, marks []proseMirrorMark) string {
	if text == "" {
		return ""
	}
	out := text
	for _, m := range slices.Backward(marks) {
		switch m.Type {
		case markBold:
			out = "**" + out + "**"
		case markItalic:
			out = "_" + out + "_"
		case markCode:
			out = "`" + out + "`"
		case markStrike:
			out = "~~" + out + "~~"
		case markLink:
			href := attrString(m.Attrs, "href")
			out = "[" + out + "](" + href + ")"
		case markUnderline:
			out = "<u>" + out + "</u>"
		case markHighlight:
			out = "==" + out + "=="
		}
	}
	return out
}

// writeAll writes parts to a builder one after the other, without
// concatenating them first.
func writeAll(b *strings.Builder, parts ...string) {
	for _, p := range parts {
		b.WriteString(p)
	}
}

// mentionTriggers are the characters a mention of each kind is typed
// with.
var mentionTriggers = map[string]string{
	"member": "@", "group": "@", "page": "#", "task": "$", "project": "%",
}

func attrBool(attrs map[string]json.RawMessage, key string) bool {
	var v bool
	if raw, ok := attrs[key]; ok {
		_ = json.Unmarshal(raw, &v)
	}
	return v
}

func attrInt(attrs map[string]json.RawMessage, key string, fallback int) int {
	raw, ok := attrs[key]
	if !ok {
		return fallback
	}
	var v int
	if err := json.Unmarshal(raw, &v); err != nil {
		return fallback
	}
	return v
}

func attrString(attrs map[string]json.RawMessage, key string) string {
	raw, ok := attrs[key]
	if !ok {
		return ""
	}
	var v string
	if err := json.Unmarshal(raw, &v); err != nil {
		return ""
	}
	return v
}
