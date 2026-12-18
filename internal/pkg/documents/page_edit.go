package documents

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"busypeople.tech/server/pkg/types"
)

// Page edits change a page's content in Markdown (AI apps, through MCP):
// all of it, or a section or a piece of text. The blocks the Markdown
// leaves as they were keep their JSON and identity, so what Markdown does
// not carry (files, comment marks, colours, columns...) and their history
// stay.

// EditAction is what a [PageEdit] does.
type EditAction string

// The actions of a [PageEdit].
const (
	// EditReplaceSection replaces a section with Markdown (none removes it).
	EditReplaceSection EditAction = "replace_section"
	// EditInsertSection inserts Markdown after a section, or at the end of
	// the page without a heading.
	EditInsertSection EditAction = "insert_section"
	// EditRemoveSection removes a section.
	EditRemoveSection EditAction = "remove_section"
	// EditReplaceText replaces a piece of the page's Markdown that occurs
	// once.
	EditReplaceText EditAction = "replace_text"
)

// ErrInvalidEdit is returned for a page edit that cannot apply; an
// [*EditError] tells which and why.
var ErrInvalidEdit = errors.New("invalid page edit")

// EditError tells why an edit of [EditPage] cannot apply.
type EditError struct {
	// Index is the edit's position among the edits, from 0.
	Index  int
	Reason string
}

// Error reads "edit 2: no heading reads "Plans"".
func (e *EditError) Error() string {
	return fmt.Sprintf("edit %d: %s", e.Index+1, e.Reason)
}

// Unwrap makes an [*EditError] an [ErrInvalidEdit].
func (e *EditError) Unwrap() error {
	return ErrInvalidEdit
}

// PageEdit is a change of a page's content.
//
// A section is a heading and what follows it, up to the next heading of
// the same or a higher level. Heading names it by its text, maybe with its
// level (`## Plans`) to tell apart headings of the same text.
type PageEdit struct {
	Action  EditAction
	Heading string
	// Markdown is the new section (replace_section, insert_section), or
	// what replaces Find (replace_text).
	Markdown string
	// Find is the Markdown replace_text changes, exactly as the page reads
	// in Markdown; it must occur once.
	Find string
}

// MarkdownConverter converts Markdown into blocks (see [ConvertMarkdown]).
type MarkdownConverter func(markdown string) ([]NewBlock, error)

// BlockRenderer renders a block in Markdown (see [BlockMarkdownLinks]).
type BlockRenderer func(content json.RawMessage) string

// ReplacePage replaces a version's blocks with Markdown. A block the
// Markdown writes as it was is kept as it was.
func ReplacePage(
	current []Block,
	markdown string,
	render BlockRenderer,
	convert MarkdownConverter,
) ([]NewBlock, error) {
	blocks, err := convert(markdown)
	if err != nil {
		return nil, err
	}
	d := newPageDraft(current, render)
	d.items = d.fresh(blocks)
	return d.blocks(), nil
}

// EditPage applies edits to a version's blocks, in order, each to what
// the ones before it left. Returns an [*EditError] for an edit that cannot
// apply, and the converter's errors. A block an edit writes as it was is
// kept as it was.
func EditPage(
	current []Block,
	edits []PageEdit,
	render BlockRenderer,
	convert MarkdownConverter,
) ([]NewBlock, error) {
	d := newPageDraft(current, render)
	for idx, e := range edits {
		err := d.apply(e, convert)
		var reason reasonError
		switch {
		case errors.As(err, &reason):
			return nil, &EditError{Index: idx, Reason: string(reason)}
		case err != nil:
			return nil, fmt.Errorf("edit %d: %w", idx+1, err)
		}
	}
	return d.blocks(), nil
}

// reasonError is why an edit cannot apply, for its [*EditError].
type reasonError string

func (r reasonError) Error() string {
	return string(r)
}

// reasonf is an [reasonError].
func reasonf(format string, args ...any) error {
	return reasonError(fmt.Sprintf(format, args...))
}

// draftBlock is a block of a page being edited, with its Markdown.
type draftBlock struct {
	block NewBlock
	md    string
	// kept tells it is a block of the edited version, as it was.
	kept bool
}

// pageDraft is a page's blocks being edited.
type pageDraft struct {
	render  BlockRenderer
	current []Block
	items   []draftBlock
}

// newPageDraft starts editing a version's blocks.
func newPageDraft(current []Block, render BlockRenderer) *pageDraft {
	d := &pageDraft{render: render, current: current, items: make([]draftBlock, 0, len(current))}
	for _, b := range current {
		d.items = append(d.items, draftBlock{
			block: NewBlock{
				ID: types.NewNullIDV7FromIDV7(&b.ID), BlockType: b.BlockType, Content: json.RawMessage(b.Content),
			},
			md:   render(b.Content),
			kept: true,
		})
	}
	return d
}

// apply applies an edit.
func (d *pageDraft) apply(e PageEdit, convert MarkdownConverter) error {
	switch e.Action {
	case EditReplaceSection, EditRemoveSection:
		start, end, err := d.section(e.Heading)
		if err != nil {
			return err
		}
		var blocks []NewBlock
		if e.Action == EditReplaceSection {
			if blocks, err = convert(e.Markdown); err != nil {
				return err
			}
		}
		d.splice(start, end, d.fresh(blocks))
	case EditInsertSection:
		if strings.TrimSpace(e.Markdown) == "" {
			return reasonf("give the Markdown of the section to insert")
		}
		at := len(d.items)
		if strings.TrimSpace(e.Heading) != "" {
			_, end, err := d.section(e.Heading)
			if err != nil {
				return err
			}
			at = end
		}
		blocks, err := convert(e.Markdown)
		if err != nil {
			return err
		}
		d.splice(at, at, d.fresh(blocks))
	case EditReplaceText:
		return d.replaceText(e.Find, e.Markdown, convert)
	default:
		return reasonf("unknown action %q", e.Action)
	}
	return nil
}

// section finds the section of a heading: its first block, and the block
// after its last.
func (d *pageDraft) section(heading string) (int, int, error) {
	level, text := parseHeading(heading)
	if text == "" {
		return 0, 0, reasonf("give the heading of the section")
	}
	found, count := -1, 0
	for idx, it := range d.items {
		if it.block.BlockType != BlockTypeHeading || level != 0 && headingLevel(it.block.Content) != level {
			continue
		}
		if headingText(it.md) == text {
			found = idx
			count++
		}
	}
	switch {
	case count == 0:
		return 0, 0, reasonf("no heading reads %q", heading)
	case count > 1 && level == 0:
		return 0, 0, reasonf(
			"%d headings read %q: give their level too (## %s), or use replace_text",
			count,
			text,
			text,
		)
	case count > 1:
		return 0, 0, reasonf("%d headings read %q: use replace_text", count, heading)
	}
	own := headingLevel(d.items[found].block.Content)
	end := found + 1
	for end < len(d.items) {
		it := d.items[end]
		if it.block.BlockType == BlockTypeHeading && headingLevel(it.block.Content) <= own {
			break
		}
		end++
	}
	return found, end, nil
}

// replaceText replaces the one occurrence of find in the page's Markdown,
// converting again the blocks it touches.
func (d *pageDraft) replaceText(find, replacement string, convert MarkdownConverter) error {
	if find == "" {
		return reasonf("give the text to find")
	}
	const sep = "\n\n"
	starts := make([]int, len(d.items))
	var page strings.Builder
	for idx, it := range d.items {
		if idx > 0 {
			page.WriteString(sep)
		}
		starts[idx] = page.Len()
		page.WriteString(it.md)
	}
	md := page.String()
	switch n := strings.Count(md, find); {
	case n == 0:
		return reasonf("the text to find is not in the page, as get_document reads it in Markdown")
	case n > 1:
		return reasonf("the text to find occurs %d times: give more of the text around it", n)
	}
	at := strings.Index(md, find)
	first, last := -1, -1
	for idx, it := range d.items {
		blockEnd := starts[idx] + len(it.md)
		if first < 0 && at < blockEnd {
			first = idx
		}
		if starts[idx] < at+len(find) {
			last = idx
		}
	}
	if first < 0 || last < first {
		return reasonf("the text to find must hold some of the page's text")
	}
	regionStart, regionEnd := starts[first], starts[last]+len(d.items[last].md)
	chunk := md[regionStart:at] + replacement
	if after := at + len(find); after < regionEnd {
		chunk += md[after:regionEnd]
	}
	blocks, err := convert(chunk)
	if err != nil {
		return err
	}
	d.splice(first, last+1, d.fresh(blocks))
	return nil
}

// fresh are blocks written by an edit, with their Markdown.
func (d *pageDraft) fresh(blocks []NewBlock) []draftBlock {
	out := make([]draftBlock, 0, len(blocks))
	for _, b := range blocks {
		out = append(out, draftBlock{block: b, md: d.render(b.Content)})
	}
	return out
}

// splice replaces the items from start to end with others.
func (d *pageDraft) splice(start, end int, with []draftBlock) {
	items := make([]draftBlock, 0, len(d.items)-(end-start)+len(with))
	items = append(items, d.items[:start]...)
	items = append(items, with...)
	d.items = append(items, d.items[end:]...)
}

// blocks are the edited blocks. A block an edit wrote with the Markdown
// and type of a block of the edited version no longer there becomes that
// block again, as it was.
func (d *pageDraft) blocks() []NewBlock {
	used := map[types.IDV7]bool{}
	for _, it := range d.items {
		if it.kept {
			used[it.block.ID.IDV7] = true
		}
	}
	gone := map[string][]int{}
	for idx, b := range d.current {
		if !used[b.ID] {
			md := d.render(b.Content)
			gone[md] = append(gone[md], idx)
		}
	}
	out := make([]NewBlock, 0, len(d.items))
	for _, it := range d.items {
		if !it.kept {
			if idx, ok := takeGone(gone, it.md, it.block.BlockType, d.current); ok {
				b := d.current[idx]
				it.block = NewBlock{
					ID: types.NewNullIDV7FromIDV7(&b.ID), BlockType: b.BlockType, Content: json.RawMessage(b.Content),
				}
			}
		}
		out = append(out, it.block)
	}
	return out
}

// takeGone takes the first block of the edited version no longer there
// with a Markdown and a type.
func takeGone(gone map[string][]int, md string, t BlockType, current []Block) (int, bool) {
	list := gone[md]
	for pos, idx := range list {
		if current[idx].BlockType == t {
			gone[md] = append(list[:pos:pos], list[pos+1:]...)
			return idx, true
		}
	}
	return 0, false
}

// parseHeading reads a section's heading: its level when it starts with
// #s (0 otherwise), and its text.
func parseHeading(heading string) (int, string) {
	h := strings.TrimSpace(heading)
	rest := strings.TrimLeft(h, "#")
	level := len(h) - len(rest)
	if level == 0 || level > 6 || !strings.HasPrefix(rest, " ") {
		return 0, h
	}
	return level, strings.TrimSpace(rest)
}

// headingText is the text of a heading's Markdown, its #s left out.
func headingText(md string) string {
	return strings.TrimSpace(strings.TrimLeft(md, "#"))
}

// headingLevel is a heading block's level; 0 when it has none.
func headingLevel(content json.RawMessage) int {
	var n struct {
		Attrs struct {
			Level int `json:"level"`
		} `json:"attrs"`
	}
	if json.Unmarshal(content, &n) != nil {
		return 0
	}
	return n.Attrs.Level
}
