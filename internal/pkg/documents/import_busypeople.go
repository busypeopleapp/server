package documents

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

// ImportResolver tells which files and messages an import may embed:
// Markdown names them by id, and only those of the page's workspace are
// kept, as embeds; the others stay text. It also tells which tasks the
// to-dos may link to: the others are dropped, the to-dos stay.
type ImportResolver interface {
	// ImportFile tells whether a file may be embedded as an image or an
	// attachment (t).
	ImportFile(ctx context.Context, t BlockType, file string) (bool, error)
	// ImportMessages returns the chat of each message that may be quoted.
	ImportMessages(ctx context.Context, messages []string) (map[string]string, error)
	// ImportTasks returns the id of each task a to-do may link to, by the
	// reference its `{task=...}` gives: an id, or a number like #123.
	ImportTasks(ctx context.Context, refs []string) (map[string]string, error)
	// ImportEmoji returns which of the shortcodes (without colons) are
	// live custom emoji of the workspace.
	ImportEmoji(ctx context.Context, shortcodes []string) (map[string]bool, error)
}

// Names of the nodes and attributes BusyPeople's Markdown carries.
const (
	nodeCallout         = "callout"
	nodeDetails         = "details"
	nodeTableOfContents = "tableOfContents"
	nodeMathInline      = "mathInline"
	attrLatex           = "latex"
	attrVariant         = "variant"
	attrEmoji           = "emoji"
	attrChat            = "chat"
	attrMessage         = "message"
	attrTarget          = "target"
	// highlightColor is the colour of an imported highlight: Markdown has
	// none.
	highlightColor = "yellow"
	// calloutDefault is the variant of an unknown alert.
	calloutDefault = "info"
	// calloutDanger is the variant of a caution.
	calloutDanger = "danger"
	// schemeFile is the link scheme of files.
	schemeFile = "file"
	// detailsClose closes a details element.
	detailsClose = "</details>"
)

var (
	// calloutPattern is an alert's first line: `[!VARIANT]` and maybe an
	// emoji.
	calloutPattern = regexp.MustCompile(`^\[!([A-Za-z]+)\][ \t]*(.*)$`)
	// summaryPattern is a details element's summary.
	summaryPattern = regexp.MustCompile(`(?is)<summary>(.*?)</summary>`)
	// detailsOpenPattern opens a details element.
	detailsOpenPattern = regexp.MustCompile(`(?i)^\s*<details[\s>]`)
	// imageWidthPattern is the display width written after an image.
	imageWidthPattern = regexp.MustCompile(`^\{width=([1-9][0-9]{0,8})\}$`)
	// breakPattern is a line break tag.
	breakPattern = regexp.MustCompile(`(?i)^<br\s*/?>$`)
	// calloutAliases maps GitHub's alerts to callout variants.
	calloutAliases = map[string]string{"note": calloutDefault, "important": calloutDefault, "caution": calloutDanger}
	// captionTargets are the blocks a bold paragraph right before titles.
	captionTargets = []string{nodeDiagram, nodeImage, nodeTable, nodeWidget}
)

// pendingEmbed is an image, attachment or message quote waiting for its
// file or message to be checked; fallback replaces it otherwise.
type pendingEmbed struct {
	node     pmNode
	id       string
	fallback pmNode
}

// settleEmbeds keeps the embeds the resolver accepts and turns the others
// into their fallback; a nil resolver accepts none.
func settleEmbeds(ctx context.Context, embeds []pendingEmbed, r ImportResolver) error {
	var quotes []pendingEmbed
	for _, e := range embeds {
		typ, _ := e.node[keyType].(string)
		if r == nil {
			e.settle(false)
			continue
		}
		if typ == nodeMessageQuote {
			quotes = append(quotes, e)
			continue
		}
		ok, err := r.ImportFile(ctx, BlockType(typ), e.id)
		if err != nil {
			return err
		}
		e.settle(ok)
	}
	if len(quotes) == 0 {
		return nil
	}
	ids := make([]string, len(quotes))
	for idx, q := range quotes {
		ids[idx] = q.id
	}
	chats, err := r.ImportMessages(ctx, ids)
	if err != nil {
		return err
	}
	for _, q := range quotes {
		chat, ok := chats[q.id]
		if ok {
			attrs, _ := q.node[keyAttrs].(pmNode)
			attrs[attrChat] = chat
		}
		q.settle(ok)
	}
	return nil
}

// pendingTask is a to-do whose `{task=...}` link waits for its task to be
// checked: ref is the id or number it gives.
type pendingTask struct {
	node pmNode
	ref  string
}

// settleTasks links the to-dos to the tasks the resolver accepts, by id;
// the others stay plain to-dos, as with a nil resolver.
func settleTasks(ctx context.Context, tasks []pendingTask, r ImportResolver) error {
	if r == nil || len(tasks) == 0 {
		return nil
	}
	refs := make([]string, 0, len(tasks))
	for _, t := range tasks {
		if !slices.Contains(refs, t.ref) {
			refs = append(refs, t.ref)
		}
	}
	ids, err := r.ImportTasks(ctx, refs)
	if err != nil {
		return err
	}
	for _, t := range tasks {
		if id, ok := ids[t.ref]; ok {
			attrs, _ := t.node[keyAttrs].(pmNode)
			attrs[attrTask] = id
		}
	}
	return nil
}

// liveEmoji returns the shortcodes of the Markdown's `:shortcode:` the
// resolver accepts as live custom emoji: they become emoji, the others
// stay text, as all do with a nil resolver.
func liveEmoji(ctx context.Context, markdown string, r ImportResolver) (map[string]bool, error) {
	candidates := EmojiCandidates(markdown)
	if r == nil || len(candidates) == 0 {
		return nil, nil
	}
	return r.ImportEmoji(ctx, candidates)
}

// takeTaskLink takes the `{task=...}` link that ends the first line of a
// to-do's first paragraph out of its text, and returns its reference
// ("" when there is none). An escaped one (`\{task=...}`) is text: it
// loses its backslash and stays. The link may span several texts (the
// parser splits them at `=`).
func (c *mdConverter) takeTaskLink(item ast.Node) string {
	para := item.FirstChild()
	if para == nil {
		return ""
	}
	run := firstLineTexts(para)
	var line strings.Builder
	for _, t := range run {
		line.Write(t.Segment.Value(c.source))
	}
	value := line.String()
	m := todoTaskLink.FindStringSubmatchIndex(value)
	if m == nil || (m[0] > 0 && !unicode.IsSpace(rune(value[m[0]-1]))) {
		return ""
	}
	if m[3] > m[2] {
		// Escaped: the text goes on after the backslash.
		t, offset := c.textAt(run, m[2])
		seg := t.Segment
		rest := ast.NewTextSegment(seg.WithStart(seg.Start + offset + 1))
		rest.SetSoftLineBreak(t.SoftLineBreak())
		rest.SetHardLineBreak(t.HardLineBreak())
		t.SetSoftLineBreak(false)
		t.SetHardLineBreak(false)
		t.Segment = seg.WithStop(seg.Start + offset)
		para.InsertAfter(para, t, rest)
		return ""
	}
	// The text ends before the link, its line break kept.
	last := run[len(run)-1]
	soft, hard := last.SoftLineBreak(), last.HardLineBreak()
	t, offset := c.textAt(run, len(strings.TrimRight(value[:m[0]], " \t")))
	t.Segment = t.Segment.WithStop(t.Segment.Start + offset)
	stop := last.NextSibling()
	for next := t.NextSibling(); next != nil && next != stop; {
		after := next.NextSibling()
		para.RemoveChild(para, next)
		next = after
	}
	t.SetSoftLineBreak(soft)
	t.SetHardLineBreak(hard)
	return value[m[4]:m[5]]
}

// firstLineTexts are the texts that end the first line of a paragraph:
// those after its last other inline, up to its first line break.
func firstLineTexts(para ast.Node) []*ast.Text {
	var run []*ast.Text
	for child := para.FirstChild(); child != nil; child = child.NextSibling() {
		t, ok := child.(*ast.Text)
		if !ok {
			run = nil
			continue
		}
		run = append(run, t)
		if t.SoftLineBreak() || t.HardLineBreak() {
			break
		}
	}
	return run
}

// textAt returns the text of run holding byte pos of their joined values,
// and pos within it.
func (c *mdConverter) textAt(run []*ast.Text, pos int) (*ast.Text, int) {
	for _, t := range run {
		n := t.Segment.Len()
		if pos < n {
			return t, pos
		}
		pos -= n
	}
	last := run[len(run)-1]
	return last, last.Segment.Len()
}

// settle keeps the embed, or replaces it with its fallback.
func (e pendingEmbed) settle(keep bool) {
	if keep {
		return
	}
	clear(e.node)
	maps.Copy(e.node, e.fallback)
}

// paragraphBlock converts a paragraph: a lone link or image to an embed,
// `[TOC]` to a table of contents, else a paragraph.
func (c *mdConverter) paragraphBlock(p ast.Node) pmNode {
	if strings.TrimSpace(c.rawText(p)) == "[TOC]" {
		return pmNode{keyType: nodeTableOfContents}
	}
	fallback := paragraph(c.inline(p, nil))
	child, width := c.sizedImage(p)
	node := c.embed(child, fallback)
	if node == nil {
		return fallback
	}
	if attrs, ok := node[keyAttrs].(pmNode); ok && width > 0 && node[keyType] == nodeImage {
		attrs[attrDisplayWidth] = width
	}
	return node
}

// sizedImage is a paragraph's only child, as soleChild, or, when the
// links read widths ([LinkBase.ImageWidths]), an image followed by
// `{width=N}` and that width.
func (c *mdConverter) sizedImage(p ast.Node) (ast.Node, int64) {
	if !c.links.ImageWidths {
		return soleChild(p), 0
	}
	image, ok := p.FirstChild().(*ast.Image)
	if !ok || image.NextSibling() == nil {
		return soleChild(p), 0
	}
	var b strings.Builder
	for n := image.NextSibling(); n != nil; n = n.NextSibling() {
		t, isText := n.(*ast.Text)
		if !isText {
			return soleChild(p), 0
		}
		b.Write(t.Segment.Value(c.source))
	}
	m := imageWidthPattern.FindStringSubmatch(strings.TrimSpace(b.String()))
	if m == nil {
		return soleChild(p), 0
	}
	width, err := strconv.ParseInt(m[1], 10, 32)
	if err != nil {
		return soleChild(p), 0
	}
	return image, width
}

// embed is the block a lone link or image stands for; nil when none.
func (c *mdConverter) embed(n ast.Node, fallback pmNode) pmNode {
	var (
		dest  string
		label string
		image *ast.Image
	)
	switch node := n.(type) {
	case *ast.Link:
		dest, label = string(node.Destination), plainText(c.inline(node, nil))
	case *ast.Image:
		dest, label, image = string(node.Destination), plainText(c.inline(node, nil)), node
	default:
		return nil
	}
	kind, target, ours := c.links.target(dest)
	if !ours {
		return nil
	}
	if kind == schemeFile {
		// Rendered escaped (fileLabel).
		label = string(util.UnescapePunctuations([]byte(label)))
	}
	if image != nil {
		if kind != schemeFile {
			return nil
		}
		return c.fileEmbed(nodeImage, target, pmNode{"alt": label, keyTitle: string(image.Title)}, fallback)
	}
	switch kind {
	case schemeFile:
		return c.fileEmbed(nodeAttachment, target, pmNode{attrName: label}, fallback)
	case ReferenceMessage:
		return c.messageEmbed(target, fallback)
	case ReferencePage:
		if id, ok := canonicalID(target); ok {
			return pmNode{keyType: nodePageLink, keyAttrs: pmNode{"document": id}}
		}
	case ReferenceEvent:
		return eventEmbed(target)
	case ReferenceProject, ReferenceTask:
		return widgetEmbed(kind, label, target)
	case ReferenceMember, ReferenceGroup:
		// Mentions, inline only.
	}
	return nil
}

// widgetEmbed is a widget of kind label on target; nil when invalid.
func widgetEmbed(kind ReferenceKind, label, target string) pmNode {
	id, ok := canonicalID(target)
	if !ok || !strings.HasPrefix(label, string(kind)+".") || !slices.Contains(widgetKinds, label) {
		return nil
	}
	return pmNode{keyType: nodeWidget, keyAttrs: pmNode{keyKind: label, attrTarget: id, "config": pmNode{}}}
}

// fileEmbed is an image or attachment of a file, pending its check.
func (c *mdConverter) fileEmbed(typ, target string, attrs, fallback pmNode) pmNode {
	id, ok := canonicalID(target)
	if !ok {
		return nil
	}
	for key, v := range attrs {
		if v == "" {
			delete(attrs, key)
		}
	}
	attrs[BlockFileAttr] = id
	node := pmNode{keyType: typ, keyAttrs: attrs}
	*c.embeds = append(*c.embeds, pendingEmbed{node: node, id: id, fallback: fallback})
	return node
}

// messageEmbed is a message quote, pending its check.
func (c *mdConverter) messageEmbed(target string, fallback pmNode) pmNode {
	id, ok := canonicalID(target)
	if !ok {
		return nil
	}
	node := pmNode{keyType: nodeMessageQuote, keyAttrs: pmNode{attrMessage: id}}
	*c.embeds = append(*c.embeds, pendingEmbed{node: node, id: id, fallback: fallback})
	return node
}

// eventEmbed is an event card of `<id>[/<occurrence>]`; nil when invalid.
func eventEmbed(target string) pmNode {
	event, occurrence, hasOccurrence := strings.Cut(target, "/")
	id, ok := canonicalID(event)
	if !ok || (hasOccurrence && !dateTime(occurrence)) {
		return nil
	}
	attrs := pmNode{"event": id}
	if hasOccurrence {
		attrs["occurrence"] = occurrence
	}
	return pmNode{keyType: nodeEventCard, keyAttrs: attrs}
}

// mention is the mention a link stands for; false when none.
func (c *mdConverter) mention(n *ast.Link) (pmNode, bool) {
	kind, target, ours := c.links.target(string(n.Destination))
	if _, known := mentionTriggers[string(kind)]; !ours || !known {
		return nil, false
	}
	id, ok := canonicalID(target)
	if !ok {
		return nil, false
	}
	return pmNode{keyType: nodeMention, keyAttrs: pmNode{keyKind: kind, "id": id}}, true
}

// callout converts a quote starting with `[!VARIANT]` to a callout; false
// for another quote.
func (c *mdConverter) callout(n *ast.Blockquote) (pmNode, bool) {
	p, ok := n.FirstChild().(*ast.Paragraph)
	if !ok || p.Lines().Len() == 0 {
		return nil, false
	}
	first := p.Lines().At(0)
	match := calloutPattern.FindStringSubmatch(strings.TrimSpace(string(first.Value(c.source))))
	if match == nil {
		return nil, false
	}
	variant := strings.ToLower(match[1])
	if alias, aliased := calloutAliases[variant]; aliased {
		variant = alias
	} else if !slices.Contains(calloutVariants, variant) {
		variant = calloutDefault
	}
	attrs := pmNode{attrVariant: variant}
	var content []pmNode
	if rest := strings.TrimSpace(match[2]); isEmoji(rest) {
		attrs[attrEmoji] = rest
	} else if rest != "" {
		content = append(content, paragraph(appendText(nil, rest, nil)))
	}
	if inline := c.inlineNodes(afterFirstLine(p), nil); len(inline) > 0 {
		content = append(content, paragraph(inline))
	}
	more, _ := c.blockList(p.NextSibling(), false)
	content = nonEmpty(append(content, more...))
	node := container(nodeCallout, content)
	node[keyAttrs] = attrs
	return node, true
}

// details converts a `<details>` element: the summary from its opening
// tag, the blocks up to `</details>`; returns it and the node after it.
func (c *mdConverter) details(open *ast.HTMLBlock) (pmNode, ast.Node) {
	raw := c.rawText(open)
	var summary []pmNode
	if match := summaryPattern.FindStringSubmatch(raw); match != nil {
		summary = c.markdownInline(match[1])
	}
	var (
		content []pmNode
		next    ast.Node
	)
	// Content on the opening tag's lines, when not followed by a blank
	// line.
	if _, after, found := strings.Cut(raw, "</summary>"); found {
		inner, closed := strings.CutSuffix(strings.TrimSpace(after), detailsClose)
		if strings.TrimSpace(inner) != "" {
			content = append(content, c.markdownBlocks(inner)...)
		}
		if closed {
			next = open.NextSibling()
		}
	}
	if next == nil {
		more, after := c.blockList(open.NextSibling(), true)
		content, next = append(content, more...), after
	}
	return container(nodeDetails, []pmNode{
		withContent(pmNode{keyType: nodeDetailsSummary}, trimEdges(summary)),
		container(nodeDetailsContent, nonEmpty(content)),
	}), next
}

// blockList converts blocks from first on; with untilClose, up to a
// `</details>` block, and returns the node after it. A bold paragraph
// right before a diagram, image, table or widget becomes its title.
func (c *mdConverter) blockList(first ast.Node, untilClose bool) ([]pmNode, ast.Node) {
	var out []pmNode
	child := first
	for child != nil {
		html, isHTML := child.(*ast.HTMLBlock)
		switch {
		case isHTML && untilClose && strings.HasPrefix(strings.ToLower(strings.TrimSpace(c.rawText(html))), detailsClose):
			return captions(out), child.NextSibling()
		case isHTML && detailsOpenPattern.MatchString(c.rawText(html)):
			var node pmNode
			node, child = c.details(html)
			out = append(out, node)
			continue
		}
		out = append(out, c.block(child)...)
		child = child.NextSibling()
	}
	return captions(out), nil
}

// markdownBlocks converts Markdown found inside raw HTML.
func (c *mdConverter) markdownBlocks(src string) []pmNode {
	sub := c.sub(src)
	out, _ := sub.blockList(sub.doc.FirstChild(), false)
	return out
}

// markdownInline converts the inline Markdown found inside raw HTML.
func (c *mdConverter) markdownInline(src string) []pmNode {
	sub := c.sub(src)
	if p, ok := sub.doc.FirstChild().(*ast.Paragraph); ok {
		return sub.inline(p, nil)
	}
	return nil
}

// sub is a converter of other Markdown, sharing the pending embeds.
func (c *mdConverter) sub(src string) *mdConverter {
	source := []byte(src)
	return &mdConverter{
		links:  c.links,
		source: source,
		doc:    newMarkdown(c.emoji).Parser().Parse(text.NewReader(source)),
		embeds: c.embeds,
		tasks:  c.tasks,
		title:  "-",
		emoji:  c.emoji,
	}
}

// rawText is the source of a node's lines.
func (c *mdConverter) rawText(n ast.Node) string {
	var b strings.Builder
	lines := n.Lines()
	for idx := range lines.Len() {
		seg := lines.At(idx)
		b.Write(seg.Value(c.source))
	}
	return b.String()
}

// rawInline handles an inline HTML tag: `<u>` and `</u>` switch
// underline, `<br>` breaks a table cell's line; other tags are dropped.
func (c *mdConverter) rawInline(n *ast.RawHTML, out []pmNode, underline *bool) []pmNode {
	switch tag := strings.ToLower(c.rawHTML(n)); {
	case tag == "<u>":
		*underline = true
	case tag == "</u>":
		*underline = false
	case c.inCell && breakPattern.MatchString(tag):
		out = append(trimEnd(out), pmNode{keyType: nodeHardBreak})
	}
	return out
}

// rawHTML is the source of an inline HTML tag.
func (c *mdConverter) rawHTML(n *ast.RawHTML) string {
	var b strings.Builder
	for idx := range n.Segments.Len() {
		seg := n.Segments.At(idx)
		b.Write(seg.Value(c.source))
	}
	return strings.TrimSpace(b.String())
}

// captions moves a bold paragraph's text to the title of the block right
// after it, when that block takes one and has none.
func captions(nodes []pmNode) []pmNode {
	out := make([]pmNode, 0, len(nodes))
	for idx, node := range nodes {
		if idx+1 < len(nodes) {
			if title, ok := captionText(node); ok && captionable(nodes[idx+1]) {
				attrs, _ := nodes[idx+1][keyAttrs].(pmNode)
				if attrs == nil {
					attrs = pmNode{}
					nodes[idx+1][keyAttrs] = attrs
				}
				attrs[keyTitle] = title
				continue
			}
		}
		out = append(out, node)
	}
	return out
}

// captionText is the text of a paragraph that is only bold text.
func captionText(node pmNode) (string, bool) {
	content, _ := node[keyContent].([]any)
	if node[keyType] != nodeParagraph || len(content) != 1 {
		return "", false
	}
	text, _ := content[0].(pmNode)
	marks, _ := text[keyMarks].([]any)
	s, _ := text[nodeText].(string)
	if len(marks) != 1 || s == "" || len([]rune(s)) > maxTitleLength {
		return "", false
	}
	mark, _ := marks[0].(pmNode)
	return s, mark[keyType] == markBold
}

// captionable tells whether a node takes a title and has none.
func captionable(node pmNode) bool {
	typ, _ := node[keyType].(string)
	if !slices.Contains(captionTargets, typ) {
		return false
	}
	attrs, _ := node[keyAttrs].(pmNode)
	title, _ := attrs[keyTitle].(string)
	return title == ""
}

// soleChild is a node's only child, white space aside; nil when it has
// none or several.
func soleChild(n ast.Node) ast.Node {
	var only ast.Node
	for child := n.FirstChild(); child != nil; child = child.NextSibling() {
		if t, ok := child.(*ast.Text); ok && t.Segment.Len() == 0 {
			continue
		}
		if only != nil {
			return nil
		}
		only = child
	}
	return only
}

// afterFirstLine is the first inline node of a paragraph's second line;
// nil when it has one line.
func afterFirstLine(p ast.Node) ast.Node {
	for child := p.FirstChild(); child != nil; child = child.NextSibling() {
		if t, ok := child.(*ast.Text); ok && (t.SoftLineBreak() || t.HardLineBreak()) {
			return child.NextSibling()
		}
	}
	return nil
}

// canonicalID is a UUID in lower case; false when s is none.
func canonicalID(s string) (string, bool) {
	id := strings.ToLower(s)
	return id, isLowerUUID(id)
}

// isEmoji tells whether s is a short run of symbols: no letter or digit.
func isEmoji(s string) bool {
	if !emoji(s) {
		return false
	}
	return !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
}

// importResolver accepts the files and messages of a workspace.
type importResolver struct {
	q repository.TXQuerier
	// files checks the files embedded; nil accepts every file, which
	// saving the blocks checks then, refusing the content.
	files     *fileResolver
	workspace types.IDV7
	// strict refuses a file that may not be embedded, rather than keeping
	// its link's text.
	strict bool
}

// ImportFile tells whether a file of the workspace may be embedded:
// every file without a file resolver.
func (r *importResolver) ImportFile(ctx context.Context, t BlockType, file string) (bool, error) {
	if r.files == nil {
		return true, nil
	}
	node := map[string]any{keyType: string(t), keyAttrs: map[string]any{BlockFileAttr: file}}
	_, err := r.files.resolve(ctx, t, node)
	if errors.Is(err, ErrInvalidBlock) && !r.strict {
		return false, nil
	}
	return err == nil, err
}

// ImportMessages returns the chats of the messages of the workspace's
// public chats.
func (r *importResolver) ImportMessages(ctx context.Context, messages []string) (map[string]string, error) {
	ids := make([]types.IDV7, 0, len(messages))
	for _, m := range messages {
		if id, err := types.NewIDV7(m); err == nil {
			ids = append(ids, id)
		}
	}
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.q.SelectQuotableMessages(ctx, &repository.SelectQuotableMessagesParams{
		Workspace: r.workspace, Messages: ids,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to read quoted messages: %w", err)
	}
	for _, row := range rows {
		out[row.ID.String()] = row.Chat.String()
	}
	return out, nil
}

// ImportEmoji returns the shortcodes of the workspace's live custom emoji
// among shortcodes.
func (r *importResolver) ImportEmoji(ctx context.Context, shortcodes []string) (map[string]bool, error) {
	rows, err := r.q.SelectWorkspaceEmojis(ctx, r.workspace)
	if err != nil {
		return nil, fmt.Errorf("failed to read the custom emoji: %w", err)
	}
	out := map[string]bool{}
	for _, row := range rows {
		if slices.Contains(shortcodes, row.Shortcode) {
			out[row.Shortcode] = true
		}
	}
	return out, nil
}

// ImportTasks returns the ids of the tasks of the workspace the references
// name, by id or number.
func (r *importResolver) ImportTasks(ctx context.Context, refs []string) (map[string]string, error) {
	out := map[string]string{}
	for _, ref := range refs {
		var (
			row *repository.SelectTaskByIDRow
			err error
		)
		if n, ok := projects.ParseTaskNumber(ref); ok {
			var byNumber *repository.SelectTaskByNumberRow
			byNumber, err = r.q.SelectTaskByNumber(ctx, &repository.SelectTaskByNumberParams{
				Workspace: r.workspace, Number: n,
			})
			if err == nil {
				row = &repository.SelectTaskByIDRow{Task: byNumber.Task}
			}
		} else if id, errID := types.NewIDV7(ref); errID == nil {
			row, err = r.q.SelectTaskByID(ctx, id)
		} else {
			continue
		}
		if db.IsErrNotFound(err) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("failed to read a to-do's task: %w", err)
		}
		if row.Task.Workspace == r.workspace {
			out[ref] = row.Task.ID.String()
		}
	}
	return out, nil
}
