package docexport

import (
	"encoding/base64"
	"fmt"
	"html"
	"slices"
	"strconv"
	"strings"
)

// htmlStyle is the stylesheet of exported HTML, also used for PDF.
const htmlStyle = `body{font-family:-apple-system,"Segoe UI",Roboto,Helvetica,Arial,sans-serif;line-height:1.5;color:#1f2328;` +
	`max-width:800px;margin:2em auto;padding:0 1em}h1,h2,h3{line-height:1.25}code{font-family:ui-monospace,Menlo,` +
	`Consolas,monospace;background:#f3f4f6;padding:.1em .3em;border-radius:4px}pre{background:#f3f4f6;padding:1em;` +
	`border-radius:6px;overflow-x:auto}pre code{background:none;padding:0}blockquote{border-left:4px solid #d0d7de;` +
	`margin:0;padding:0 1em;color:#57606a}table{border-collapse:collapse;margin:1em 0}th,td{border:1px solid #d0d7de;` +
	`padding:.4em .6em;vertical-align:top}th{background:#f6f8fa}ul.tasks{list-style:none;padding-left:1.2em}` +
	`.callout{border:1px solid #d0d7de;border-radius:6px;padding:.6em 1em;background:#f6f8fa}.columns{display:flex;gap:1em}` +
	`.columns>div{flex:1}mark{background:#fff3b0}.toc{border:1px solid #d0d7de;border-radius:6px;padding:.6em 1em}` +
	`.comments{border-top:1px solid #d0d7de;margin-top:2em}.comment{margin:.4em 0 .4em 1em}.meta{color:#57606a;` +
	`font-size:.85em}footer{color:#57606a;font-size:.8em;margin-top:3em}` +
	`p.diagram img{max-width:100%;height:auto}figure.captioned{margin:1em 0}.caption-title{margin:0 0 .4em}` +
	`figure.captioned figcaption{color:#57606a;font-size:.9em;margin-top:.4em}` +
	`.embed{border:1px dashed #d0d7de;border-radius:6px;padding:.5em .8em;margin:.6em 0;color:#57606a}` +
	`.embed strong{color:#1f2328;margin-right:.4em}figure.image{margin:1em 0}figure.image img{max-width:100%;height:auto}` +
	`figure.image figcaption{color:#57606a;font-size:.9em;margin-top:.4em}ul.tasks li>p:first-child{margin:.2em 0}math[display=block]{margin:.6em 0}` +
	`img.emoji{height:1.25em;width:auto;vertical-align:-.25em}`

// HTML renders a document as a standalone HTML page. Texts are escaped and
// links keep only the targets the content schema accepted.
func HTML(d Document) ([]byte, error) {
	doc, err := parse(d.Content)
	if err != nil {
		return nil, err
	}
	r := htmlRenderer{
		view: newView(d), headings: headings(doc), diagrams: d.Diagrams, images: d.Images, emoji: d.Emoji,
	}
	var b strings.Builder
	b.WriteString("<!doctype html>\n<html><head><meta charset=\"utf-8\"><title>")
	b.WriteString(html.EscapeString(d.Title))
	b.WriteString("</title><style>" + htmlStyle + "</style></head><body>\n<h1>")
	b.WriteString(html.EscapeString(d.Title))
	b.WriteString("</h1>\n")
	if d.TableOfContents {
		r.toc(&b)
	}
	for _, n := range doc.Content {
		r.block(&b, n)
	}
	if len(d.Comments) > 0 {
		r.comments(&b, doc, d.texts(), d.Comments)
	}
	if !d.ExportedAt.IsZero() {
		fmt.Fprintf(&b, "<footer>%s</footer>\n", html.EscapeString(r.view.moment(d.ExportedAt)))
	}
	b.WriteString("</body></html>\n")
	return []byte(b.String()), nil
}

// closeDiv closes a div.
const closeDiv = "</div>\n"

// htmlRenderer renders nodes to HTML.
type htmlRenderer struct {
	view     view
	headings []heading
	diagrams map[string][]byte
	images   map[string]Image
	emoji    map[string]Image
}

// toc writes a table of contents.
func (r *htmlRenderer) toc(b *strings.Builder) {
	if len(r.headings) == 0 {
		return
	}
	b.WriteString("<nav class=\"toc\"><ul>")
	for _, h := range r.headings {
		fmt.Fprintf(b, "<li style=\"margin-left:%dem\">%s</li>", (h.level-1)*1, html.EscapeString(h.text))
	}
	b.WriteString("</ul></nav>\n")
}

// block writes a block node; one with a title or a description comes as
// a figure, its title above and its description as caption.
func (r *htmlRenderer) block(b *strings.Builder, n node) {
	title, description := stringAttr(n, keyTitle), stringAttr(n, keyDescription)
	if !captioned[n.Type] || title == "" && description == "" {
		r.blockBody(b, n)
		return
	}
	b.WriteString("<figure class=\"captioned\">")
	if title != "" {
		writeAll(b, "<p class=\"caption-title\"><strong>", html.EscapeString(title), "</strong></p>\n")
	}
	r.blockBody(b, n)
	if description != "" {
		writeAll(b, "<figcaption>", strings.ReplaceAll(html.EscapeString(description), "\n", "<br>"), "</figcaption>")
	}
	b.WriteString("</figure>\n")
}

// blockBody writes a block node without its title and description.
func (r *htmlRenderer) blockBody(b *strings.Builder, n node) {
	switch n.Type {
	case typeParagraph:
		b.WriteString("<p>")
		r.inline(b, n.Content)
		b.WriteString("</p>\n")
	case typeHeading:
		level := strconv.Itoa(min(intAttr(n, "level")+1, 6))
		writeAll(b, "<h", level, ">")
		r.inline(b, n.Content)
		writeAll(b, "</h", level, ">\n")
	case typeCodeBlock:
		writeAll(b, "<pre><code>", html.EscapeString(plain(n)), "</code></pre>\n")
	case typeHorizontalRule:
		b.WriteString("<hr>\n")
	case typeTableOfContents:
		r.toc(b)
	case typeMathBlock:
		latex := stringAttr(n, "latex")
		if mml, ok := mathML(latex, true); ok {
			writeAll(b, mml, "\n")
			return
		}
		writeAll(b, "<pre><code>", html.EscapeString(latex), "</code></pre>\n")
	case typeDiagram:
		r.diagram(b, n)
	case typeImage:
		if !r.image(b, n) {
			r.container(b, n)
		}
	default:
		r.container(b, n)
	}
}

// diagram writes a Mermaid diagram: its image, its alternative text the
// description or the title; or its source without an image.
func (r *htmlRenderer) diagram(b *strings.Builder, n node) {
	if data, width, _, ok := diagramImage(r.diagrams, n); ok {
		fmt.Fprintf(b, "<p class=\"diagram\"><img alt=\"%s\" width=\"%d\" src=\"data:image/png;base64,%s\"></p>\n",
			html.EscapeString(orDefault(stringAttr(n, keyDescription), stringAttr(n, keyTitle))), width,
			base64.StdEncoding.EncodeToString(data))
		return
	}
	writeAll(b, "<pre><code>", html.EscapeString(stringAttr(n, "source")), "</code></pre>\n")
}

// image writes an image block: the picture, its title as caption; false
// without its file's content.
func (r *htmlRenderer) image(b *strings.Builder, n node) bool {
	img, ok := r.images[stringAttr(n, fileAttr)]
	if !ok || !htmlImageTypes[img.MimeType] {
		return false
	}
	width, _ := imageSize(n, img)
	writeAll(
		b,
		`<figure class="image"><img alt="`,
		html.EscapeString(stringAttr(n, "alt")),
		`" width="`,
		strconv.Itoa(
			width,
		),
		`" src="data:`,
		img.MimeType,
		";base64,",
		base64.StdEncoding.EncodeToString(img.Data),
		`">`,
	)
	if title := stringAttr(n, keyTitle); title != "" {
		writeAll(b, "<figcaption>", html.EscapeString(title), "</figcaption>")
	}
	b.WriteString("</figure>\n")
	return true
}

// container writes a block holding blocks.
func (r *htmlRenderer) container(b *strings.Builder, n node) {
	open, closing := containerTags(n)
	if open == "" {
		if kind, detail, ok := r.view.embed(n); ok {
			writeAll(b, "<div class=\"embed\"><strong>", html.EscapeString(kind), "</strong>",
				html.EscapeString(detail), closeDiv)
			return
		}
	}
	b.WriteString(open)
	for idx, c := range n.Content {
		if idx == 0 && n.Type == "taskItem" && c.Type == typeParagraph {
			// The checkbox starts the item's first line.
			writeAll(b, "<p>", checkbox(n))
			r.inline(b, c.Content)
			b.WriteString("</p>\n")
			continue
		}
		r.block(b, c)
	}
	b.WriteString(closing)
}

// containerTags are the tags around a container's content; none for a node
// rendered as a label.
func containerTags(n node) (string, string) {
	switch n.Type {
	case typeBlockquote:
		return "<blockquote>\n", "</blockquote>\n"
	case typeBulletList:
		return "<ul>\n", "</ul>\n"
	case typeOrderedList:
		return fmt.Sprintf("<ol start=\"%d\">\n", intAttr(n, "start")), "</ol>\n"
	case typeTaskList:
		return "<ul class=\"tasks\">\n", "</ul>\n"
	case "listItem", "taskItem":
		return "<li>", "</li>\n"
	case typeTable:
		return "<table>\n", "</table>\n"
	case "tableRow":
		return "<tr>", "</tr>\n"
	case "tableHeader":
		return "<th" + spanAttrs(n) + ">", "</th>"
	case "tableCell":
		return "<td" + spanAttrs(n) + ">", "</td>"
	case typeCallout:
		return "<div class=\"callout\">" + html.EscapeString(stringAttr(n, "emoji")) + " ", closeDiv
	case typeDetails:
		return "<details open>", "</details>\n"
	case "detailsSummary":
		return "<summary>", "</summary>\n"
	case typeColumns:
		return "<div class=\"columns\">", closeDiv
	case "column", "detailsContent":
		return "<div>", closeDiv
	}
	return "", ""
}

// spanAttrs are a cell's colspan and rowspan.
func spanAttrs(n node) string {
	var out string
	if c := intAttr(n, "colspan"); c > 1 {
		out += fmt.Sprintf(" colspan=\"%d\"", c)
	}
	if r := intAttr(n, "rowspan"); r > 1 {
		out += fmt.Sprintf(" rowspan=\"%d\"", r)
	}
	return out
}

// inline writes inline nodes.
func (r *htmlRenderer) inline(b *strings.Builder, nodes []node) {
	for _, n := range nodes {
		switch n.Type {
		case typeText:
			writeMarked(b, html.EscapeString(n.Text), n.Marks)
		case "hardBreak":
			b.WriteString("<br>")
		case typeCustomEmoji:
			r.customEmoji(b, n)
		case typeMathInline:
			if mml, ok := mathML(stringAttr(n, "latex"), false); ok {
				b.WriteString(mml)
			} else {
				writeMarked(b, "<code>"+html.EscapeString(stringAttr(n, "latex"))+"</code>", n.Marks)
			}
		default:
			if label := r.view.atom(n); label != "" {
				writeMarked(b, "<span class=\"atom\">"+html.EscapeString(label)+"</span>", n.Marks)
			} else {
				r.inline(b, n.Content)
			}
		}
	}
}

// customEmoji writes a custom emoji: its image at the text's height, else
// its `:shortcode:`.
func (r *htmlRenderer) customEmoji(b *strings.Builder, n node) {
	text := html.EscapeString(emojiText(n))
	img, ok := r.emoji[stringAttr(n, "shortcode")]
	if !ok || !htmlImageTypes[img.MimeType] {
		writeMarked(b, text, n.Marks)
		return
	}
	writeAll(b, `<img class="emoji" alt="`, text, `" title="`, text, `" src="data:`, img.MimeType, ";base64,",
		base64.StdEncoding.EncodeToString(img.Data), `">`)
}

// writeMarked writes escaped text under marks.
func writeMarked(b *strings.Builder, text string, marks []mark) {
	var closing []string
	for _, m := range marks {
		open, end := markTags(m)
		if open == "" {
			continue
		}
		b.WriteString(open)
		closing = append(closing, end)
	}
	b.WriteString(text)
	for _, end := range slices.Backward(closing) {
		b.WriteString(end)
	}
}

// markTags are the tags of a mark; none for a mark without rendering.
func markTags(m mark) (string, string) {
	switch m.Type {
	case "bold":
		return "<strong>", "</strong>"
	case "italic":
		return "<em>", "</em>"
	case "underline":
		return "<u>", "</u>"
	case "strike":
		return "<s>", "</s>"
	case "code":
		return "<code>", "</code>"
	case "highlight":
		return "<mark>", "</mark>"
	case "link":
		target, _ := m.Attrs["href"].(string)
		return "<a href=\"" + html.EscapeString(target) + "\">", "</a>"
	}
	return "", ""
}

// comments writes comment threads as endnotes: each with its quote, or
// what it is on.
func (r *htmlRenderer) comments(b *strings.Builder, doc node, words texts, threads []Thread) {
	writeAll(b, "<section class=\"comments\"><h2>", html.EscapeString(words.Comments), "</h2>\n")
	for idx, t := range threads {
		fmt.Fprintf(b, "<p><strong>%d.</strong> ", idx+1)
		if t.Quote != "" {
			writeAll(b, "<em>“", html.EscapeString(t.Quote), "”</em>")
		} else if context := r.view.threadContext(doc, t); context != "" {
			writeAll(b, "<em>", html.EscapeString(context), "</em>")
		}
		if t.Resolved {
			writeAll(b, " <span class=\"meta\">(", html.EscapeString(words.Resolved), ")</span>")
		}
		b.WriteString("</p>\n")
		for _, c := range t.Comments {
			fmt.Fprintf(b, "<div class=\"comment\"><span class=\"meta\">%s, %s</span><br>%s</div>\n",
				html.EscapeString(c.Author), html.EscapeString(r.view.moment(c.At)),
				strings.ReplaceAll(html.EscapeString(c.Text), "\n", "<br>"))
		}
	}
	b.WriteString("</section>\n")
}

// checkbox is a to-do's checkbox, and a space.
func checkbox(item node) string {
	if boolAttr(item, "checked") {
		return "☑ "
	}
	return "☐ "
}
