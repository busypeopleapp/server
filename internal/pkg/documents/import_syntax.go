package documents

import (
	"bytes"
	"regexp"
	"unicode"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// EmojiCandidates returns the shortcodes, without colons, of what may be
// custom emoji in Markdown (`:shortcode:`), once each, in order.
func EmojiCandidates(markdown string) []string {
	var out []string
	seen := map[string]bool{}
	// A match takes the character before its colon: matches back to back
	// (`:a::b:`) are read again from their colon.
	for rest := markdown; ; {
		loc := emojiCandidate.FindStringSubmatchIndex(rest)
		if loc == nil {
			return out
		}
		if sc := rest[loc[2]:loc[3]]; !seen[sc] {
			seen[sc] = true
			out = append(out, sc)
		}
		rest = rest[loc[3]:]
	}
}

// mathBlockNode is a `$$` block of the Markdown BusyPeople writes; its
// lines are the LaTeX.
type mathBlockNode struct {
	ast.BaseBlock
}

// Kind is the node's kind.
func (n *mathBlockNode) Kind() ast.NodeKind { return kindMathBlock }

// IsRaw tells the lines are not Markdown.
func (n *mathBlockNode) IsRaw() bool { return true }

// Dump writes the node, for debugging.
func (n *mathBlockNode) Dump(source []byte, level int) { ast.DumpHelper(n, source, level, nil, nil) }

// mathInlineNode is a `$...$` formula.
type mathInlineNode struct {
	ast.BaseInline

	latex string
}

// Kind is the node's kind.
func (n *mathInlineNode) Kind() ast.NodeKind { return kindMathInline }

// Dump writes the node, for debugging.
func (n *mathInlineNode) Dump(source []byte, level int) { ast.DumpHelper(n, source, level, nil, nil) }

// customEmojiNode is the `:shortcode:` of a live custom emoji.
type customEmojiNode struct {
	ast.BaseInline

	shortcode string
}

// Kind is the node's kind.
func (n *customEmojiNode) Kind() ast.NodeKind { return kindCustomEmoji }

// Dump writes the node, for debugging.
func (n *customEmojiNode) Dump(source []byte, level int) { ast.DumpHelper(n, source, level, nil, nil) }

// highlightNode is `==text==`.
type highlightNode struct {
	ast.BaseInline
}

// Kind is the node's kind.
func (n *highlightNode) Kind() ast.NodeKind { return kindHighlight }

// Dump writes the node, for debugging.
func (n *highlightNode) Dump(source []byte, level int) { ast.DumpHelper(n, source, level, nil, nil) }

// Priorities of the parsers below: before paragraphs, and alongside
// strikethrough.
const (
	mathBlockPriority = 650
	inlinePriority    = 500
	// highlightLength is the length of `==`.
	highlightLength = 2
)

var (
	kindMathBlock   = ast.NewNodeKind("MathBlock")
	kindMathInline  = ast.NewNodeKind("MathInline")
	kindHighlight   = ast.NewNodeKind("Highlight")
	kindCustomEmoji = ast.NewNodeKind("CustomEmoji")
)

// emojiCandidate matches what may be a custom emoji's `:shortcode:`, at
// the start or after a character that is not a letter or digit (see
// [wordChar]).
var (
	emojiCandidate = regexp.MustCompile(`(?:^|[^\pL\pN]):([a-z0-9_-]{2,32}):`)
	// emojiShortcode matches a `:shortcode:` starting a text.
	emojiShortcode = regexp.MustCompile(`^:([a-z0-9_-]{2,32}):`)
)

// newMarkdown is the Markdown parser of imports: GitHub's tables,
// strikethrough and task lists, and the math, highlights and custom emoji
// BusyPeople writes; emoji are the live custom emoji's shortcodes.
func newMarkdown(emoji map[string]bool) goldmark.Markdown {
	inline := []util.PrioritizedValue{
		util.Prioritized(mathInlineParser{}, inlinePriority),
		util.Prioritized(highlightParser{}, inlinePriority),
	}
	if len(emoji) > 0 {
		inline = append(inline, util.Prioritized(customEmojiParser{live: emoji}, inlinePriority))
	}
	return goldmark.New(
		goldmark.WithExtensions(extension.Table, extension.Strikethrough, extension.TaskList),
		goldmark.WithParserOptions(
			parser.WithBlockParsers(util.Prioritized(mathBlockParser{}, mathBlockPriority)),
			parser.WithInlineParsers(inline...),
		),
	)
}

// wordChar tells whether r is a letter or a digit: a colon after one does
// not open a custom emoji (`10:30:`, `page:example:`).
func wordChar(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r)
}

// mathBlockParser parses `$$` blocks: a `$$` line, the LaTeX, a `$$` line.
type mathBlockParser struct{}

// Trigger is the first character of a block.
func (mathBlockParser) Trigger() []byte { return []byte{'$'} }

// Open opens a block on a `$$` line.
func (mathBlockParser) Open(_ ast.Node, reader text.Reader, pc parser.Context) (ast.Node, parser.State) {
	line, _ := reader.PeekLine()
	pos := pc.BlockOffset()
	if pos < 0 || !isMathFence(line[pos:]) {
		return nil, parser.NoChildren
	}
	reader.AdvanceToEOL()
	return &mathBlockNode{}, parser.NoChildren
}

// Continue adds a line, up to the closing `$$`.
func (mathBlockParser) Continue(node ast.Node, reader text.Reader, _ parser.Context) parser.State {
	line, segment := reader.PeekLine()
	if isMathFence(util.TrimLeftSpace(line)) {
		reader.AdvanceToEOL()
		return parser.Close
	}
	segment.ForceNewline = true
	node.Lines().Append(segment)
	reader.AdvanceToEOL()
	return parser.Continue | parser.NoChildren
}

// Close does nothing.
func (mathBlockParser) Close(ast.Node, text.Reader, parser.Context) {}

// CanInterruptParagraph tells a paragraph is not cut by `$$`.
func (mathBlockParser) CanInterruptParagraph() bool { return false }

// CanAcceptIndentedLine tells an indented `$$` is code.
func (mathBlockParser) CanAcceptIndentedLine() bool { return false }

// mathInlineParser parses `$...$`: no space inside the dollars, and no digit
// right after the closing one, so prices stay text.
type mathInlineParser struct{}

// Trigger is the first character of a formula.
func (mathInlineParser) Trigger() []byte { return []byte{'$'} }

// Parse parses a formula.
func (mathInlineParser) Parse(_ ast.Node, block text.Reader, _ parser.Context) ast.Node {
	line, _ := block.PeekLine()
	if len(line) < 3 || line[1] == '$' || isSpace(line[1]) {
		return nil
	}
	end := 1
	for {
		next := bytes.IndexByte(line[end:], '$')
		if next < 0 {
			return nil
		}
		end += next
		if line[end-1] != '\\' {
			break
		}
		end++
	}
	if isSpace(line[end-1]) || (end+1 < len(line) && line[end+1] >= '0' && line[end+1] <= '9') {
		return nil
	}
	node := &mathInlineNode{latex: string(line[1:end])}
	block.Advance(end + 1)
	return node
}

// customEmojiParser parses the `:shortcode:` of a live custom emoji; other
// shortcodes stay text.
type customEmojiParser struct {
	live map[string]bool
}

// Trigger is the opening colon.
func (customEmojiParser) Trigger() []byte { return []byte{':'} }

// Parse parses a live custom emoji.
func (p customEmojiParser) Parse(_ ast.Node, block text.Reader, _ parser.Context) ast.Node {
	if wordChar(block.PrecendingCharacter()) {
		return nil
	}
	line, _ := block.PeekLine()
	loc := emojiShortcode.FindSubmatchIndex(line)
	if loc == nil {
		return nil
	}
	shortcode := string(line[loc[2]:loc[3]])
	if !p.live[shortcode] {
		return nil
	}
	block.Advance(loc[1])
	return &customEmojiNode{shortcode: shortcode}
}

// highlightParser parses `==` delimiters.
type highlightParser struct{}

// Trigger is the delimiter's character.
func (highlightParser) Trigger() []byte { return []byte{'='} }

// Parse pushes a `==` delimiter.
func (highlightParser) Parse(_ ast.Node, block text.Reader, pc parser.Context) ast.Node {
	before := block.PrecendingCharacter()
	line, segment := block.PeekLine()
	node := parser.ScanDelimiter(line, before, 1, highlightDelimiter{})
	if node == nil || node.OriginalLength != highlightLength || before == '=' {
		return nil
	}
	node.Segment = segment.WithStop(segment.Start + node.OriginalLength)
	block.Advance(node.OriginalLength)
	pc.PushDelimiter(node)
	return node
}

// highlightDelimiter matches `==` pairs.
type highlightDelimiter struct{}

// IsDelimiter tells whether b delimits a highlight.
func (highlightDelimiter) IsDelimiter(b byte) bool { return b == '=' }

// CanOpenCloser tells whether two delimiters pair.
func (highlightDelimiter) CanOpenCloser(opener, closer *parser.Delimiter) bool {
	return opener.Char == closer.Char
}

// OnMatch is the node of a pair.
func (highlightDelimiter) OnMatch(int) ast.Node { return &highlightNode{} }

// isMathFence tells whether a line is `$$`, white space aside.
func isMathFence(line []byte) bool {
	return bytes.Equal(bytes.TrimSpace(line), []byte("$$"))
}

// isSpace tells whether b is white space.
func isSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}
