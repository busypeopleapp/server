// Package docexport renders documents, as ProseMirror JSON, to standalone
// HTML (also the input of PDF conversion) and to DOCX. It is pure: callers
// load the content and resolve the labels of what it references.
package docexport

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"strings"
	"time"
)

// ErrInvalidContent is returned when the content is not a ProseMirror doc.
var ErrInvalidContent = errors.New("invalid document content")

// Document is what is exported.
type Document struct {
	// Title is the document's name.
	Title string
	// Content is the ProseMirror doc.
	Content json.RawMessage
	// Labels are the display names of what the content references, by id:
	// members, groups, pages, tasks and projects.
	Labels map[string]string
	// Comments, when set, are appended as endnotes.
	Comments []Thread
	// TableOfContents puts a table of contents first.
	TableOfContents bool
	// ExportedAt is when the export was made, written in its footer.
	ExportedAt time.Time
	// Diagrams are the PNG images of Mermaid diagrams, drawn at
	// [DiagramScale], by source (see [DiagramSources]). A diagram without
	// one shows its source as code.
	Diagrams map[string][]byte
	// CommentsTitle and ResolvedLabel are the translated titles of the
	// comments section and of a resolved thread; English when empty.
	CommentsTitle string
	ResolvedLabel string
	// Names are the translated names of block kinds, by node type
	// (`diagram`, `messageQuote`, ...) or widget kind (`project.taskList`),
	// and [NameThreadOnPage]: they label what the export cannot render and
	// what a comment thread is on. A missing name shows its key.
	Names map[string]string
	// Dates formats dates for the reader.
	Dates Dates
	// Images are the contents of the image blocks' files, by file id (see
	// [ImageFiles]). An image without one shows as a box.
	Images map[string]Image
	// Emoji are the images of the live custom emoji, by shortcode (see
	// [EmojiShortcodes]): HTML (and PDF) draws them in the text. An emoji
	// without one, and every emoji in DOCX, shows as its `:shortcode:`.
	Emoji map[string]Image
}

// DiagramScale is how many image pixels of a diagram draw a CSS pixel.
const DiagramScale = 2

// DiagramSources returns the sources of the content's Mermaid diagrams,
// once each, in order.
func DiagramSources(content json.RawMessage) []string {
	doc, err := parse(content)
	if err != nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	var walk func(node)
	walk = func(n node) {
		if n.Type == typeDiagram {
			if src := stringAttr(n, "source"); src != "" && !seen[src] {
				seen[src] = true
				out = append(out, src)
			}
		}
		for _, c := range n.Content {
			walk(c)
		}
	}
	walk(doc)
	return out
}

// texts are the words an export writes.
type texts struct {
	Comments string
	Resolved string
}

// texts returns the words of the export, English by default.
func (d Document) texts() texts {
	return texts{Comments: orDefault(d.CommentsTitle, "Comments"), Resolved: orDefault(d.ResolvedLabel, "resolved")}
}

// Thread is a comment thread, as exported.
type Thread struct {
	Quote string
	// Block is the id of the top-level block a thread is on, when it is on
	// a whole block: the export names the block instead of a quote.
	Block    string
	Resolved bool
	Comments []Comment
}

// Comment is a comment, as exported.
type Comment struct {
	Author string
	At     time.Time
	Text   string
}

// Node types the exports handle by name more than once.
const (
	typeText            = "text"
	typeParagraph       = "paragraph"
	typeHeading         = "heading"
	typeOrderedList     = "orderedList"
	typeTaskList        = "taskList"
	typeDiagram         = "diagram"
	typeCodeBlock       = "codeBlock"
	typeMathBlock       = "mathBlock"
	typeTable           = "table"
	typeMathInline      = "mathInline"
	typeCustomEmoji     = "customEmoji"
	typeWidget          = "widget"
	typeImage           = "image"
	typeBlockquote      = "blockquote"
	typeBulletList      = "bulletList"
	typeCallout         = "callout"
	typeDetails         = "details"
	typeColumns         = "columns"
	typeHorizontalRule  = "horizontalRule"
	typeTableOfContents = "tableOfContents"
)

// Keys of the title and description of captioned blocks.
const (
	keyTitle       = "title"
	keyDescription = "description"
)

// captioned are the blocks with an optional title and description.
var captioned = map[string]bool{
	typeCodeBlock: true,
	typeMathBlock: true,
	typeTable:     true,
	typeDiagram:   true,
	typeWidget:    true,
}

// node is a ProseMirror node.
type node struct {
	Type    string         `json:"type"`
	Attrs   map[string]any `json:"attrs,omitempty"`
	Content []node         `json:"content,omitempty"`
	Marks   []mark         `json:"marks,omitempty"`
	Text    string         `json:"text,omitempty"`
}

// mark is a ProseMirror mark.
type mark struct {
	Type  string         `json:"type"`
	Attrs map[string]any `json:"attrs,omitempty"`
}

// heading is a heading of the document, for its table of contents.
type heading struct {
	level int
	text  string
}

// parse decodes a ProseMirror doc.
func parse(content json.RawMessage) (node, error) {
	var doc node
	if err := json.Unmarshal(content, &doc); err != nil || doc.Type != "doc" {
		return node{}, fmt.Errorf("%w: %w", ErrInvalidContent, errors.Join(err, errors.New("not a doc")))
	}
	return doc, nil
}

// headings returns the headings of a node, in order.
func headings(n node) []heading {
	var out []heading
	if n.Type == typeHeading {
		out = append(out, heading{level: intAttr(n, "level"), text: plain(n)})
	}
	for _, c := range n.Content {
		out = append(out, headings(c)...)
	}
	return out
}

// plain is the text of a node.
func plain(n node) string {
	switch n.Type {
	case typeText:
		return n.Text
	case typeCustomEmoji:
		return emojiText(n)
	}
	var b strings.Builder
	for _, c := range n.Content {
		b.WriteString(plain(c))
	}
	return b.String()
}

// emojiText is a custom emoji's `:shortcode:`.
func emojiText(n node) string {
	return ":" + stringAttr(n, "shortcode") + ":"
}

// stringAttr is a string attribute.
func stringAttr(n node, key string) string {
	s, _ := n.Attrs[key].(string)
	return s
}

// intAttr is an integer attribute, 1 without it (a heading's level, a
// list's start, a cell's span).
func intAttr(n node, key string) int {
	if v, ok := n.Attrs[key].(float64); ok {
		return int(v)
	}
	return 1
}

// boolAttr is a boolean attribute.
func boolAttr(n node, key string) bool {
	b, _ := n.Attrs[key].(bool)
	return b
}

// diagramImage is a diagram's image and its display size in CSS pixels;
// false without a valid PNG image.
func diagramImage(diagrams map[string][]byte, n node) ([]byte, int, int, bool) {
	data, ok := diagrams[stringAttr(n, "source")]
	if !ok {
		return nil, 0, 0, false
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width == 0 || cfg.Height == 0 {
		return nil, 0, 0, false
	}
	return data, max(cfg.Width/DiagramScale, 1), max(cfg.Height/DiagramScale, 1), true
}

// writeAll writes parts one after the other, without concatenating them
// first.
func writeAll(b *strings.Builder, parts ...string) {
	for _, p := range parts {
		b.WriteString(p)
	}
}

// orDefault returns s, or def when empty.
func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
