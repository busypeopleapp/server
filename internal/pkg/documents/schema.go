package documents

import (
	"encoding/json"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf16"

	reactions "busypeople.tech/server/pkg/emoji"
)

// The ProseMirror schema a document's content follows: the nodes and
// marks, their attributes and what each node holds. A document's profile
// ([Profile]) decides which of them it allows; [CheckBlocks] refuses
// anything else, at any depth.

// Groups of nodes a content rule refers to.
const (
	groupBlock  = "block"
	groupInline = "inline"
)

// Limits of the schema's texts.
const (
	maxAltLength         = 500
	maxTitleLength       = 500
	maxHrefLength        = 2048
	maxLatexBlockLength  = 10_000
	maxLatexInlineLength = 2_000
	maxDiagramLength     = 20_000
	maxDescriptionLength = 2_000
	maxEmojiUnits        = 16
	maxNameLength        = 1024
	maxLanguageLength    = 32
	maxRelLength         = 100
)

// attrCheck tells whether a set (not null) attribute value is valid.
type attrCheck func(v any) bool

// attrSpec is an attribute of a node or a mark: null or missing unless
// required; stamped ones are written by the server and taken as they come.
type attrSpec struct {
	required bool
	check    attrCheck
}

// contentRule is what a node holds.
type contentRule struct {
	// atom nodes hold nothing.
	atom bool
	// inline nodes hold text and inline nodes; text only, without marks,
	// when textOnly.
	inline   bool
	textOnly bool
	// children are the node types (or groups) a node holds, at least min
	// and at most max of them (0: no maximum).
	children []string
	min, max int
	// first is the type the first child must be (a list item's paragraph).
	first string
	// sequence is the exact children, in order (details).
	sequence []string
}

// nodeSpec is a node type of the schema.
type nodeSpec struct {
	group   string
	content contentRule
	attrs   map[string]attrSpec
	// id tells the node carries a block id ([BlockIDAttr]).
	id bool
}

var (
	codeLanguagePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9+#._-]*$`)
	datePattern         = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	timePattern         = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)
)

// nodeSpecs are the nodes of the schema, by type.
var nodeSpecs = map[string]nodeSpec{
	nodeParagraph: {group: groupBlock, id: true, content: contentRule{inline: true}},
	"heading": {group: groupBlock, id: true, content: contentRule{inline: true}, attrs: map[string]attrSpec{
		"level": {required: true, check: intUpTo(3)},
	}},
	"blockquote":     {group: groupBlock, id: true, content: blocks()},
	"horizontalRule": {group: groupBlock, id: true, content: contentRule{atom: true}},
	"bulletList":     {group: groupBlock, id: true, content: contentRule{children: []string{nodeListItem}, min: 1}},
	"orderedList": {group: groupBlock, id: true, content: contentRule{children: []string{nodeListItem}, min: 1},
		attrs: map[string]attrSpec{
			"start": {check: intUpTo(math.MaxInt32)},
			// type is the marker style Tiptap's ordered list carries.
			"type": {check: oneOf("1", "a", "A", "i", "I")},
		}},
	nodeListItem: {id: true, content: contentRule{children: []string{groupBlock}, min: 1, first: nodeParagraph}},
	"codeBlock": {group: groupBlock, id: true, content: contentRule{inline: true, textOnly: true},
		attrs: captioned(map[string]attrSpec{"language": {check: codeLanguage}})},
	"image": {group: groupBlock, id: true, content: contentRule{atom: true}, attrs: map[string]attrSpec{
		BlockFileAttr:    {required: true, check: isUUID},
		"alt":            {check: stringUpTo(maxAltLength)},
		keyTitle:         {check: stringUpTo(maxTitleLength)},
		attrDisplayWidth: {check: positiveNumber},
		attrWidth:        {check: anyValue},
		attrHeight:       {check: anyValue},
	}},
	"attachment": {group: groupBlock, id: true, content: contentRule{atom: true}, attrs: map[string]attrSpec{
		BlockFileAttr: {required: true, check: isUUID},
		"display":     {check: oneOf("card", "preview")},
		attrName:      {check: anyValue},
		attrMimeType:  {check: anyValue},
		attrSize:      {check: anyValue},
	}},
	nodeTable: {group: groupBlock, id: true, content: contentRule{children: []string{"tableRow"}, min: 1},
		attrs: captioned(map[string]attrSpec{"borders": {check: oneOf("all", "outer", "rows", "none")}})},
	"tableRow":    {content: contentRule{children: []string{"tableHeader", "tableCell"}, min: 1}},
	"tableHeader": {content: blocks(), attrs: cellAttrs()},
	"tableCell":   {content: blocks(), attrs: cellAttrs()},
	"callout": {group: groupBlock, id: true, content: blocks(), attrs: map[string]attrSpec{
		"variant": {required: true, check: oneOf(calloutVariants...)},
		"emoji":   {check: emoji},
	}},
	"details": {
		group:   groupBlock,
		id:      true,
		content: contentRule{sequence: []string{nodeDetailsSummary, nodeDetailsContent}},
		attrs:   map[string]attrSpec{"open": {check: isBool}},
	},
	nodeDetailsSummary: {content: contentRule{inline: true}},
	nodeDetailsContent: {content: blocks()},
	nodeColumns: {
		group:   groupBlock,
		id:      true,
		content: contentRule{children: []string{nodeColumn}, min: 2, max: 4},
	},
	"column":   {content: blocks(), attrs: map[string]attrSpec{"width": {check: share}}},
	"taskList": {group: groupBlock, id: true, content: contentRule{children: []string{nodeTaskItem}, min: 1}},
	nodeTaskItem: {id: true, content: contentRule{children: []string{groupBlock}, min: 1, first: nodeParagraph},
		attrs: map[string]attrSpec{"checked": {required: true, check: isBool}, "task": {check: isUUID}}},
	"tableOfContents": {group: groupBlock, id: true, content: contentRule{atom: true},
		attrs: map[string]attrSpec{"maxLevel": {check: intUpTo(3)}}},
	nodeMathBlock: {group: groupBlock, id: true, content: contentRule{atom: true},
		attrs: captioned(map[string]attrSpec{"latex": {required: true, check: stringUpTo(maxLatexBlockLength)}})},
	nodeDiagram: {group: groupBlock, id: true, content: contentRule{atom: true}, attrs: captioned(map[string]attrSpec{
		keyKind:  {required: true, check: oneOf("mermaid")},
		"source": {required: true, check: stringUpTo(maxDiagramLength)},
	})},
	nodeMessageQuote: {group: groupBlock, id: true, content: contentRule{atom: true}, attrs: map[string]attrSpec{
		"chat": {required: true, check: isUUID}, "message": {required: true, check: isUUID},
	}},
	nodeEventCard: {group: groupBlock, id: true, content: contentRule{atom: true}, attrs: map[string]attrSpec{
		"event": {required: true, check: isUUID}, "occurrence": {check: dateTime},
	}},
	nodePageLink: {group: groupBlock, id: true, content: contentRule{atom: true},
		attrs: map[string]attrSpec{"document": {required: true, check: isUUID}}},
	nodeWidget: {group: groupBlock, id: true, content: contentRule{atom: true}, attrs: captioned(map[string]attrSpec{
		keyKind:  {required: true, check: oneOf(widgetKinds...)},
		"target": {required: true, check: isUUID},
		"config": {required: true, check: isObject},
	})},
	nodeText:    {group: groupInline},
	"hardBreak": {group: groupInline, content: contentRule{atom: true}},
	"mathInline": {group: groupInline, content: contentRule{atom: true},
		attrs: map[string]attrSpec{"latex": {required: true, check: stringUpTo(maxLatexInlineLength)}}},
	nodeMention: {group: groupInline, content: contentRule{atom: true}, attrs: map[string]attrSpec{
		keyKind: {required: true, check: oneOf("member", "group", "page", "task", "project")},
		"id":    {required: true, check: isUUID},
	}},
	// customEmoji is a custom emoji of the workspace, by shortcode (without
	// colons). A deleted emoji's node stays: it shows as `:shortcode:`.
	nodeCustomEmoji: {group: groupInline, content: contentRule{atom: true}, attrs: map[string]attrSpec{
		attrShortcode: {required: true, check: shortcode},
	}},
	nodeDateMention: {group: groupInline, content: contentRule{atom: true}, attrs: map[string]attrSpec{
		"date": {required: true, check: date},
		"time": {check: clock},
		"zone": {check: timeZone},
		// remind asks for a reminder at the date (9:00 without a time).
		"remind": {check: isBool},
	}},
}

// palette is the colours of highlights and table cells: a fixed set, which
// clients tint for light and dark themes.
var palette = []string{"yellow", "green", "blue", "pink", "purple", "red", "orange", "gray"}

// cellAttrs are the attributes of table headers and cells.
func cellAttrs() map[string]attrSpec {
	return map[string]attrSpec{
		"colspan":    {check: intUpTo(math.MaxInt32)},
		"rowspan":    {check: intUpTo(math.MaxInt32)},
		"colwidth":   {check: columnWidths},
		"align":      {check: oneOf("left", "center", "right")},
		"background": {check: oneOf(palette...)},
	}
}

// calloutVariants are the variants of callouts.
var calloutVariants = []string{"info", "tip", "warning", "danger", "success", "neutral"}

// widgetKinds are the kinds of widget blocks.
var widgetKinds = []string{
	"project.card", "project.progress", "project.taskCounts", "project.taskList",
	"task.card", "task.progress", "task.taskList",
}

// markSpecs are the marks of the schema, by type.
var markSpecs = map[string]map[string]attrSpec{
	"bold":        nil,
	"italic":      nil,
	"strike":      nil,
	markUnderline: nil,
	markCode:      nil,
	// target, rel and class are the attributes Tiptap's link carries.
	"link": {
		"href":   {required: true, check: href},
		"target": {check: oneOf("_blank")},
		"rel":    {check: stringUpTo(maxRelLength)},
		"class":  {check: never},
		keyTitle: {check: stringUpTo(maxTitleLength)},
	},
	markHighlight: {"color": {required: true, check: oneOf(palette...)}},
	markComment:   {"thread": {required: true, check: isUUID}},
}

// profileSchema is what a profile allows.
type profileSchema struct {
	nodes map[string]bool
	marks map[string]bool
}

// profileSchemas are what each profile allows: a comment holds basic
// formatting and code blocks; a description everything but widgets and
// comment marks; a page everything.
var profileSchemas = func() map[Profile]profileSchema {
	comment := []string{
		nodeParagraph, "hardBreak", "bulletList", "orderedList", nodeListItem, "blockquote", nodeText,
		"image", nodeMention, nodeDateMention, nodeCustomEmoji, "codeBlock",
	}
	description := append(slices.Clone(comment),
		"heading", "horizontalRule", "attachment",
		"callout", "details", nodeDetailsSummary, nodeDetailsContent, nodeColumns, nodeColumn, "taskList", nodeTaskItem,
		"tableOfContents", "mathBlock", "mathInline", nodeDiagram, nodeMessageQuote, nodeEventCard,
		"table", "tableRow", "tableHeader", "tableCell", nodePageLink,
	)
	page := append(slices.Clone(description), nodeWidget)
	marks := []string{markBold, markItalic, markStrike, markUnderline, markCode, markHighlight, markLink}
	set := func(names []string) map[string]bool {
		out := make(map[string]bool, len(names))
		for _, n := range names {
			out[n] = true
		}
		return out
	}
	return map[Profile]profileSchema{
		ProfileComment:              {nodes: set(comment), marks: set(marks)},
		ProfileTaskDescription:      {nodes: set(description), marks: set(marks)},
		ProfileMilestoneDescription: {nodes: set(description), marks: set(marks)},
		ProfilePage:                 {nodes: set(page), marks: set(append(slices.Clone(marks), markComment))},
	}
}()

// blocks is the content rule of a node holding one block or more.
func blocks() contentRule {
	return contentRule{children: []string{groupBlock}, min: 1}
}

func anyValue(any) bool { return true }

func never(any) bool { return false }

func isBool(v any) bool {
	_, ok := v.(bool)
	return ok
}

// captioned adds the optional `title` and `description` of the blocks
// shown as figures (code, math, tables, diagrams, widgets) to their
// attributes.
func captioned(attrs map[string]attrSpec) map[string]attrSpec {
	attrs[keyTitle] = attrSpec{check: stringUpTo(maxTitleLength)}
	attrs[keyDescription] = attrSpec{check: stringUpTo(maxDescriptionLength)}
	return attrs
}

func isObject(v any) bool {
	_, ok := v.(map[string]any)
	return ok
}

func isUUID(v any) bool {
	s, ok := v.(string)
	return ok && isLowerUUID(s)
}

// intUpTo checks an integer from 1 to highest.
func intUpTo(highest int64) attrCheck {
	return func(v any) bool {
		n, ok := v.(json.Number)
		if !ok {
			return false
		}
		i, err := n.Int64()
		return err == nil && i >= 1 && i <= highest
	}
}

func positiveNumber(v any) bool {
	n, ok := v.(json.Number)
	if !ok {
		return false
	}
	f, err := n.Float64()
	return err == nil && f > 0
}

func share(v any) bool {
	n, ok := v.(json.Number)
	if !ok {
		return false
	}
	f, err := n.Float64()
	return err == nil && f > 0 && f <= 1
}

func columnWidths(v any) bool {
	list, ok := v.([]any)
	if !ok {
		return false
	}
	for _, w := range list {
		if w != nil && !positiveNumber(w) {
			return false
		}
	}
	return true
}

func stringUpTo(maxLength int) attrCheck {
	return func(v any) bool {
		s, ok := v.(string)
		return ok && len([]rune(s)) <= maxLength
	}
}

func oneOf(values ...string) attrCheck {
	return func(v any) bool {
		s, ok := v.(string)
		return ok && slices.Contains(values, s)
	}
}

func codeLanguage(v any) bool {
	s, ok := v.(string)
	return ok && len(s) <= maxLanguageLength && codeLanguagePattern.MatchString(s)
}

func emoji(v any) bool {
	s, ok := v.(string)
	if !ok || s == "" {
		return false
	}
	return len(utf16.Encode([]rune(s))) <= maxEmojiUnits
}

// shortcode tells whether v is a custom emoji's shortcode, without colons.
func shortcode(v any) bool {
	s, ok := v.(string)
	return ok && reactions.ValidShortcode(s)
}

func href(v any) bool {
	s, ok := v.(string)
	if !ok || s == "" || len(s) > maxHrefLength {
		return false
	}
	u, err := url.Parse(s)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return u.Host != ""
	case "mailto", "tel":
		return u.Opaque != "" || u.Path != ""
	default:
		return false
	}
}

func dateTime(v any) bool {
	s, ok := v.(string)
	if !ok {
		return false
	}
	_, err := time.Parse(time.RFC3339, s)
	return err == nil
}

func date(v any) bool {
	s, ok := v.(string)
	if !ok || !datePattern.MatchString(s) {
		return false
	}
	_, err := time.Parse(time.DateOnly, s)
	return err == nil
}

func clock(v any) bool {
	s, ok := v.(string)
	return ok && timePattern.MatchString(s)
}

func timeZone(v any) bool {
	s, ok := v.(string)
	if !ok || s == "" {
		return false
	}
	_, err := time.LoadLocation(s)
	return err == nil
}

// isLowerUUID tells whether s is a lowercase UUID.
func isLowerUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, r := range s {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
				return false
			}
		}
	}
	return true
}
