package documents

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/yuin/goldmark/ast"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/pkg/types"
)

// ImportFormat is a format pages are imported from.
type ImportFormat string

const (
	// ImportMarkdown is Markdown, with GitHub's tables, strikethrough and
	// task lists, and what BusyPeople's Markdown export writes.
	ImportMarkdown ImportFormat = "markdown"
	// ImportHTML is HTML.
	ImportHTML ImportFormat = "html"
	// MaxImportSize is the largest content imported, in bytes.
	MaxImportSize = 1 << 20
	// maxHeadingLevel is the deepest heading of the schema.
	maxHeadingLevel = 3
	// diagramMermaid is the language, and the diagram kind, of Mermaid.
	diagramMermaid = "mermaid"
)

var (
	// ErrInvalidImport is returned for an unknown format, or too large a
	// content.
	ErrInvalidImport = errors.New("invalid import")
	// ErrEmptyImport is returned when nothing could be imported.
	ErrEmptyImport = errors.New("nothing to import")
)

// ImportParams carries a page to create from imported content.
type ImportParams struct {
	Workspace types.IDV7
	Folder    types.NullIDV7
	// Name is the page's name; the first heading (or "Imported page") when
	// empty.
	Name    string
	Format  ImportFormat
	Content string
	Actor   *types.IDV7
	// ImageWidths reads an image's display width written after it (see
	// [LinkBase.ImageWidths]).
	ImageWidths bool
	// StrictFiles refuses a file the page may not embed with
	// [ErrInvalidBlock], instead of keeping its link's text.
	StrictFiles bool
}

// Keys and names of ProseMirror nodes, as imports build them.
const (
	keyType         = "type"
	keyAttrs        = "attrs"
	keyContent      = "content"
	nodeDoc         = "doc"
	nodeTable       = "table"
	nodeTableRow    = "tableRow"
	nodeTableHeader = "tableHeader"
	nodeTableCell   = "tableCell"
	nodeTaskList    = "taskList"
	attrChecked     = "checked"
	attrTask        = "task"
	attrStart       = "start"
	attrLevel       = "level"
)

// pmNode is a ProseMirror node being built.
type pmNode = map[string]any

// Import creates a page from Markdown or HTML: what the schema holds is
// kept (headings up to level 3, lists, to-dos, quotes, code, tables,
// links, emphasis, and BusyPeople's own Markdown); images become links,
// unless they are files of the workspace; the rest becomes text.
func (i *Instance) Import(ctx context.Context, params ImportParams) (Document, error) {
	if len(params.Content) > MaxImportSize {
		return Document{}, ErrInvalidImport
	}
	links, err := i.LinkBase(ctx, params.Workspace)
	if err != nil {
		return Document{}, err
	}
	links.ImageWidths = params.ImageWidths
	var out Document
	err = i.write(ctx, nil, func(q repository.TXQuerier, tx pgx.Tx) error {
		resolver := &importResolver{
			q:         q,
			workspace: params.Workspace,
			files:     &fileResolver{i: i, tx: tx, workspace: params.Workspace, cache: map[types.IDV7]*files.File{}},
			strict:    params.StrictFiles,
		}
		raw, title, errConvert := ConvertImport(ctx, params.Format, params.Content, links, resolver)
		if errConvert != nil {
			return errConvert
		}
		blocks, errConvert := ParseProseMirror(raw)
		if errConvert != nil {
			return errConvert
		}
		created, errCreate := i.Create(ctx, CreateParams{
			Workspace: params.Workspace,
			Folder:    params.Folder,
			Name:      importName(params.Name, title),
			Actor:     params.Actor,
		}, tx)
		if errCreate != nil {
			return errCreate
		}
		out = created
		_, errCreate = i.CreateVersion(
			ctx,
			CreateVersionParams{Document: out.ID, Blocks: blocks, Actor: params.Actor},
			tx,
		)
		return errCreate
	})
	return out, err
}

// ConvertImport converts Markdown or HTML into a ProseMirror doc of the
// page schema; returns it and its first heading's text. A Markdown page
// starting with a first-level heading loses it: that heading is its name. The Markdown's
// BusyPeople links are read under links (others stay text), and the
// resolver tells which files and messages it may embed (none when nil).
func ConvertImport(
	ctx context.Context,
	format ImportFormat,
	content string,
	links LinkBase,
	resolver ImportResolver,
) (json.RawMessage, string, error) {
	if len(content) > MaxImportSize {
		return nil, "", ErrInvalidImport
	}
	var (
		nodes []pmNode
		title string
	)
	switch format {
	case ImportMarkdown:
		var err error
		if nodes, title, err = markdownNodes(ctx, content, links, resolver); err != nil {
			return nil, "", err
		}
		nodes = dropTitleHeading(nodes)
	case ImportHTML:
		nodes, title = htmlToNodes(content)
	default:
		return nil, "", ErrInvalidImport
	}
	if len(nodes) == 0 {
		return nil, "", ErrEmptyImport
	}
	raw, err := json.Marshal(pmNode{keyType: nodeDoc, keyContent: nodes})
	if err != nil {
		return nil, "", fmt.Errorf("failed to encode an import: %w", err)
	}
	return raw, title, nil
}

// ConvertMarkdown converts Markdown into blocks of a page, like
// [ConvertImport] but keeping a first-level heading that starts it: it
// writes part or all of a page's content, whose name is apart. Markdown
// with nothing to show has no block.
func ConvertMarkdown(
	ctx context.Context,
	content string,
	links LinkBase,
	resolver ImportResolver,
) ([]NewBlock, error) {
	if len(content) > MaxImportSize {
		return nil, ErrInvalidImport
	}
	nodes, _, err := markdownNodes(ctx, content, links, resolver)
	if err != nil || len(nodes) == 0 {
		return nil, err
	}
	raw, err := json.Marshal(pmNode{keyType: nodeDoc, keyContent: nodes})
	if err != nil {
		return nil, fmt.Errorf("failed to encode Markdown: %w", err)
	}
	return ParseProseMirror(raw)
}

// markdownNodes converts Markdown to ProseMirror nodes, its embeds and the
// to-dos' task links checked by the resolver; returns them and the first
// heading's text.
func markdownNodes(
	ctx context.Context,
	content string,
	links LinkBase,
	resolver ImportResolver,
) ([]pmNode, string, error) {
	emoji, err := liveEmoji(ctx, content, resolver)
	if err != nil {
		return nil, "", err
	}
	nodes, title, embeds, tasks := markdownToNodes(content, links, emoji)
	if err = settleEmbeds(ctx, embeds, resolver); err != nil {
		return nil, "", err
	}
	if err = settleTasks(ctx, tasks, resolver); err != nil {
		return nil, "", err
	}
	return nodes, title, nil
}

// markdownToNodes converts Markdown to ProseMirror nodes; returns them,
// the first heading's text, and the embeds and the to-dos' task links
// waiting for a check.
func markdownToNodes(
	src string,
	links LinkBase,
	emoji map[string]bool,
) ([]pmNode, string, []pendingEmbed, []pendingTask) {
	source := []byte(src)
	var (
		embeds []pendingEmbed
		tasks  []pendingTask
	)
	c := mdConverter{
		source: source,
		doc:    newMarkdown(emoji).Parser().Parse(text.NewReader(source)),
		embeds: &embeds,
		tasks:  &tasks,
		links:  links,
		emoji:  emoji,
	}
	return c.blocks(c.doc), c.title, embeds, tasks
}

// mdConverter converts a goldmark tree.
type mdConverter struct {
	doc    ast.Node
	embeds *[]pendingEmbed
	tasks  *[]pendingTask
	links  LinkBase
	source []byte
	title  string
	// emoji are the shortcodes of the live custom emoji.
	emoji map[string]bool
	// inCell tells inline content is a table cell's, where <br> breaks.
	inCell bool
}

// blocks converts the block children of a node.
func (c *mdConverter) blocks(n ast.Node) []pmNode {
	out, _ := c.blockList(n.FirstChild(), false)
	return out
}

// block converts a block node; nothing for what has no equivalent.
func (c *mdConverter) block(n ast.Node) []pmNode {
	switch node := n.(type) {
	case *ast.Heading:
		inline := c.inline(node, nil)
		if c.title == "" {
			c.title = plainText(inline)
		}
		return []pmNode{withContent(pmNode{
			keyType: nodeHeading, keyAttrs: pmNode{attrLevel: min(node.Level, maxHeadingLevel)},
		}, trimEdges(inline))}
	case *ast.Paragraph, *ast.TextBlock:
		return []pmNode{c.paragraphBlock(node)}
	case *ast.Blockquote:
		if callout, ok := c.callout(node); ok {
			return []pmNode{callout}
		}
		return []pmNode{container(nodeBlockquote, nonEmpty(c.blocks(node)))}
	case *mathBlockNode:
		return mathBlock(c.code(node))
	case *ast.ThematicBreak:
		return []pmNode{{keyType: nodeHorizontalRule}}
	case *ast.FencedCodeBlock:
		language := string(node.Language(c.source))
		if strings.EqualFold(language, diagramMermaid) {
			if d, ok := diagram(c.code(node)); ok {
				return []pmNode{d}
			}
		}
		return []pmNode{c.codeBlock(node, language)}
	case *ast.CodeBlock:
		return []pmNode{c.codeBlock(node, "")}
	case *ast.List:
		return []pmNode{c.list(node)}
	case *east.Table:
		return []pmNode{c.table(node)}
	case *ast.HTMLBlock:
		return nil
	}
	if n.HasChildren() {
		return c.blocks(n)
	}
	return nil
}

// codeBlock converts a code block, keeping a language the schema accepts.
func (c *mdConverter) codeBlock(n ast.Node, language string) pmNode {
	node := pmNode{keyType: nodeCodeBlock}
	if language != "" && codeLanguage(language) {
		node[keyAttrs] = pmNode{"language": language}
	}
	if code := c.code(n); code != "" {
		node[keyContent] = []any{pmNode{keyType: nodeText, nodeText: code}}
	}
	return node
}

// code is the text of a code block, without its last line breaks.
func (c *mdConverter) code(n ast.Node) string {
	var b strings.Builder
	lines := n.Lines()
	for idx := range lines.Len() {
		seg := lines.At(idx)
		b.Write(seg.Value(c.source))
	}
	return strings.TrimRight(b.String(), "\n")
}

// list converts a list, a to-do list when its items have checkboxes.
func (c *mdConverter) list(n *ast.List) pmNode {
	var items []pmNode
	todo := false
	for item := n.FirstChild(); item != nil; item = item.NextSibling() {
		node, isTodo := c.listItem(item)
		todo = todo || isTodo
		items = append(items, node)
	}
	if todo {
		for _, item := range items {
			if item[keyType] == nodeListItem {
				item[keyType] = nodeTaskItem
				item[keyAttrs] = pmNode{attrChecked: false}
			}
		}
		return container(nodeTaskList, items)
	}
	if n.IsOrdered() {
		list := container(nodeOrderedList, items)
		if n.Start > 1 {
			list[keyAttrs] = pmNode{attrStart: n.Start}
		}
		return list
	}
	return container(nodeBulletList, items)
}

// listItem converts a list item; true for a to-do, whose `{task=...}`
// link waits for its check.
func (c *mdConverter) listItem(item ast.Node) (pmNode, bool) {
	checked, isTodo := taskState(item)
	var task string
	if isTodo {
		task = c.takeTaskLink(item)
	}
	content := c.blocks(item)
	if len(content) == 0 || content[0][keyType] != nodeParagraph {
		content = append([]pmNode{paragraph(nil)}, content...)
	}
	if !isTodo {
		return container(nodeListItem, content), false
	}
	node := container(nodeTaskItem, content)
	node[keyAttrs] = pmNode{attrChecked: checked}
	if task != "" && c.tasks != nil {
		*c.tasks = append(*c.tasks, pendingTask{node: node, ref: task})
	}
	return node, true
}

// table converts a table.
func (c *mdConverter) table(n *east.Table) pmNode {
	var rows []pmNode
	for row := n.FirstChild(); row != nil; row = row.NextSibling() {
		cellType := nodeTableCell
		if _, header := row.(*east.TableHeader); header {
			cellType = nodeTableHeader
		}
		var cells []pmNode
		for cell := row.FirstChild(); cell != nil; cell = cell.NextSibling() {
			c.inCell = true
			cells = append(cells, container(cellType, []pmNode{paragraph(c.inline(cell, nil))}))
			c.inCell = false
		}
		if len(cells) > 0 {
			rows = append(rows, container(nodeTableRow, cells))
		}
	}
	return container(nodeTable, rows)
}

// inline converts the inline children of a node, under marks.
func (c *mdConverter) inline(n ast.Node, marks []pmNode) []pmNode {
	return c.inlineNodes(n.FirstChild(), marks)
}

// inlineNodes converts inline nodes from first on, under marks; `<u>` and
// `</u>` underline what is between them.
func (c *mdConverter) inlineNodes(first ast.Node, outer []pmNode) []pmNode {
	var out []pmNode
	underline := false
	for child := first; child != nil; child = child.NextSibling() {
		marks := outer
		if underline {
			marks = withMark(outer, pmNode{keyType: markUnderline})
		}
		switch node := child.(type) {
		case *ast.Text:
			out = appendText(out, string(node.Segment.Value(c.source)), marks)
			if node.HardLineBreak() {
				out = append(out, pmNode{keyType: nodeHardBreak})
			} else if node.SoftLineBreak() {
				out = appendText(out, " ", marks)
			}
		case *ast.String:
			out = appendText(out, string(node.Value), marks)
		case *ast.CodeSpan:
			out = appendText(out, c.codeSpan(node), withMark(marks, pmNode{keyType: markCode}))
		case *ast.Emphasis:
			mark := markItalic
			if node.Level >= 2 {
				mark = markBold
			}
			out = appendInline(out, c.inline(node, withMark(marks, pmNode{keyType: mark})))
		case *east.Strikethrough:
			out = appendInline(out, c.inline(node, withMark(marks, pmNode{keyType: markStrike})))
		case *ast.Link:
			if m, ok := c.mention(node); ok {
				out = append(out, m)
				continue
			}
			out = appendInline(out, c.inline(node, linkMarks(marks, string(node.Destination))))
		case *highlightNode:
			mark := pmNode{keyType: markHighlight, keyAttrs: pmNode{"color": highlightColor}}
			out = appendInline(out, c.inline(node, withMark(marks, mark)))
		case *mathInlineNode:
			out = append(out, mathInline(node.latex, marks)...)
		case *customEmojiNode:
			out = append(out, pmNode{keyType: nodeCustomEmoji, keyAttrs: pmNode{attrShortcode: node.shortcode}})
		case *ast.RawHTML:
			out = c.rawInline(node, out, &underline)
		case *ast.AutoLink:
			url := string(node.URL(c.source))
			out = appendText(out, url, linkMarks(marks, url))
		case *ast.Image:
			label := plainText(c.inline(node, nil))
			if label == "" {
				label = string(node.Destination)
			}
			out = appendText(out, label, linkMarks(marks, string(node.Destination)))
		case *east.TaskCheckBox:
		default:
			out = appendInline(out, c.inline(node, marks))
		}
	}
	return out
}

// codeSpan is the text of a code span.
func (c *mdConverter) codeSpan(n *ast.CodeSpan) string {
	var b strings.Builder
	for child := n.FirstChild(); child != nil; child = child.NextSibling() {
		if t, ok := child.(*ast.Text); ok {
			b.Write(t.Segment.Value(c.source))
		}
	}
	return b.String()
}

// taskState tells whether a list item is a to-do, and whether checked.
func taskState(item ast.Node) (bool, bool) {
	first := item.FirstChild()
	if first == nil {
		return false, false
	}
	if box, ok := first.FirstChild().(*east.TaskCheckBox); ok {
		return box.IsChecked, true
	}
	return false, false
}

// paragraph is a paragraph holding inline nodes.
func paragraph(inline []pmNode) pmNode {
	return withContent(pmNode{keyType: nodeParagraph}, trimEdges(inline))
}

// trimEdges trims the white space at the start and end of inline nodes,
// dropping texts left empty.
func trimEdges(inline []pmNode) []pmNode {
	return trimEnd(trimStart(inline))
}

// trimStart trims the white space at the start of inline nodes, dropping
// texts left empty.
func trimStart(inline []pmNode) []pmNode {
	for len(inline) > 0 {
		first, _ := inline[0][nodeText].(string)
		if inline[0][keyType] != nodeText {
			break
		}
		if trimmed := strings.TrimLeft(first, " \t\n"); trimmed != "" {
			inline[0][nodeText] = trimmed
			break
		}
		inline = inline[1:]
	}
	return inline
}

// trimEnd trims the white space at the end of inline nodes, dropping texts
// left empty.
func trimEnd(inline []pmNode) []pmNode {
	for len(inline) > 0 {
		last := len(inline) - 1
		s, _ := inline[last][nodeText].(string)
		if inline[last][keyType] != nodeText {
			break
		}
		if trimmed := strings.TrimRight(s, " \t\n"); trimmed != "" {
			inline[last][nodeText] = trimmed
			break
		}
		inline = inline[:last]
	}
	return inline
}

// dropTitleHeading drops a first-level heading starting the page, as the
// Markdown export writes the page's name, when more follows: it names the
// page instead.
func dropTitleHeading(nodes []pmNode) []pmNode {
	if len(nodes) < 2 || nodes[0][keyType] != nodeHeading {
		return nodes
	}
	if attrs, _ := nodes[0][keyAttrs].(pmNode); attrs[attrLevel] != 1 {
		return nodes
	}
	return nodes[1:]
}

// importName is the name of an imported page: the one given, else the
// first heading, else "Imported page".
func importName(given, title string) string {
	name := strings.TrimSpace(given)
	if name == "" {
		name = title
	}
	if name == "" {
		name = "Imported page"
	}
	if runes := []rune(name); len(runes) > MaxDocumentNameLength {
		name = string(runes[:MaxDocumentNameLength])
	}
	return name
}

// mathBlock is a math block of latex; nothing when empty, and a code block
// when too long.
func mathBlock(latex string) []pmNode {
	switch {
	case strings.TrimSpace(latex) == "":
		return nil
	case len([]rune(latex)) > maxLatexBlockLength:
		return []pmNode{{keyType: nodeCodeBlock, keyContent: []any{pmNode{keyType: nodeText, nodeText: latex}}}}
	}
	return []pmNode{{keyType: nodeMathBlock, keyAttrs: pmNode{attrLatex: latex}}}
}

// mathInline is a formula of latex; text when too long.
func mathInline(latex string, marks []pmNode) []pmNode {
	if len([]rune(latex)) > maxLatexInlineLength {
		return appendText(nil, "$"+latex+"$", marks)
	}
	return []pmNode{{keyType: nodeMathInline, keyAttrs: pmNode{attrLatex: latex}}}
}

// diagram is a Mermaid diagram block of source; false when source is empty
// or too long for a diagram (it then stays a code block).
func diagram(source string) (pmNode, bool) {
	if strings.TrimSpace(source) == "" || len([]rune(source)) > maxDiagramLength {
		return nil, false
	}
	return pmNode{keyType: nodeDiagram, keyAttrs: pmNode{keyKind: diagramMermaid, "source": source}}, true
}

// container is a node holding nodes.
func container(typ string, content []pmNode) pmNode {
	return withContent(pmNode{keyType: typ}, content)
}

// withContent sets a node's content, if any.
func withContent(node pmNode, content []pmNode) pmNode {
	if len(content) > 0 {
		list := make([]any, len(content))
		for idx, c := range content {
			list[idx] = c
		}
		node[keyContent] = list
	}
	return node
}

// appendText appends text under marks, to the last text when it has the
// same marks; nothing for empty text.
func appendText(out []pmNode, s string, marks []pmNode) []pmNode {
	if s == "" {
		return out
	}
	marks = codeAlone(marks)
	node := pmNode{keyType: nodeText, nodeText: s}
	if len(marks) > 0 {
		list := make([]any, len(marks))
		for idx, m := range marks {
			list[idx] = m
		}
		node[keyMarks] = list
	}
	if len(out) > 0 && sameMarks(out[len(out)-1], node) {
		last, _ := out[len(out)-1][nodeText].(string)
		out[len(out)-1][nodeText] = last + s
		return out
	}
	return append(out, node)
}

// appendInline appends inline nodes, merging texts with the same marks.
func appendInline(out, nodes []pmNode) []pmNode {
	for _, n := range nodes {
		if len(out) > 0 && sameMarks(out[len(out)-1], n) {
			last, _ := out[len(out)-1][nodeText].(string)
			s, _ := n[nodeText].(string)
			out[len(out)-1][nodeText] = last + s
			continue
		}
		out = append(out, n)
	}
	return out
}

// sameMarks tells whether two nodes are texts with the same marks.
func sameMarks(a, b pmNode) bool {
	if a[keyType] != nodeText || b[keyType] != nodeText {
		return false
	}
	ma, errA := json.Marshal(a[keyMarks])
	mb, errB := json.Marshal(b[keyMarks])
	return errA == nil && errB == nil && bytes.Equal(ma, mb)
}

// codeAlone makes marks the schema takes when they hold code, which goes
// with no other mark: code in a link stays a link, without code; code
// under other marks keeps code alone.
func codeAlone(marks []pmNode) []pmNode {
	hasCode := slices.ContainsFunc(marks, func(m pmNode) bool { return m[keyType] == markCode })
	if !hasCode || len(marks) == 1 {
		return marks
	}
	if slices.ContainsFunc(marks, func(m pmNode) bool { return m[keyType] == markLink }) {
		return slices.DeleteFunc(slices.Clone(marks), func(m pmNode) bool { return m[keyType] == markCode })
	}
	return []pmNode{{keyType: markCode}}
}

// withMark returns marks with one more, once per type.
func withMark(marks []pmNode, mark pmNode) []pmNode {
	for _, m := range marks {
		if m[keyType] == mark[keyType] {
			return marks
		}
	}
	return append(append([]pmNode{}, marks...), mark)
}

// linkMarks returns marks with a link, when the schema accepts its target.
func linkMarks(marks []pmNode, target string) []pmNode {
	if !href(target) {
		return marks
	}
	return withMark(marks, pmNode{keyType: markLink, keyAttrs: pmNode{"href": target}})
}

// plainText is the text of inline nodes.
func plainText(inline []pmNode) string {
	var b strings.Builder
	for _, n := range inline {
		if s, ok := n[nodeText].(string); ok {
			b.WriteString(s)
		}
	}
	return strings.TrimSpace(b.String())
}
