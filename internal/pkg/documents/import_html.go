package documents

import (
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// htmlToNodes converts HTML to ProseMirror nodes; returns them and the
// first heading's text (or the title).
func htmlToNodes(src string) ([]pmNode, string) {
	root, err := html.Parse(strings.NewReader(src))
	if err != nil {
		return nil, ""
	}
	c := htmlConverter{}
	body := findElement(root, atom.Body)
	if body == nil {
		body = root
	}
	if title := findElement(root, atom.Title); title != nil {
		c.title = strings.TrimSpace(textOf(title))
	}
	return c.blocks(body), c.title
}

// htmlConverter converts an HTML tree.
type htmlConverter struct {
	title string
}

// blocks converts the children of an element, gathering loose inline
// content into paragraphs.
func (c *htmlConverter) blocks(n *html.Node) []pmNode {
	var (
		out    []pmNode
		inline []pmNode
	)
	flush := func() {
		if plainText(inline) != "" {
			out = append(out, paragraph(inline))
		}
		inline = nil
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if block, ok := c.block(child); ok {
			flush()
			out = append(out, block...)
			continue
		}
		inline = append(inline, c.inline(child, nil)...)
	}
	flush()
	return out
}

// block converts a block element; false for inline content.
func (c *htmlConverter) block(n *html.Node) ([]pmNode, bool) {
	if n.Type != html.ElementNode {
		return nil, false
	}
	switch a := n.DataAtom; {
	case anyAtom(a, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6):
		level, _ := strconv.Atoi(n.Data[1:])
		inline := trimEdges(c.inline(n, nil))
		if c.title == "" {
			c.title = plainText(inline)
		}
		return []pmNode{withContent(pmNode{
			keyType: nodeHeading, keyAttrs: pmNode{attrLevel: min(level, maxHeadingLevel)},
		}, inline)}, true
	case anyAtom(a, atom.P):
		return []pmNode{paragraph(c.inline(n, nil))}, true
	case anyAtom(a, atom.Blockquote):
		return []pmNode{container(nodeBlockquote, nonEmpty(c.blocks(n)))}, true
	case anyAtom(a, atom.Hr):
		return []pmNode{{keyType: nodeHorizontalRule}}, true
	case anyAtom(a, atom.Pre):
		code := strings.TrimRight(textOf(n), "\n")
		if isMermaid(n) {
			if d, ok := diagram(code); ok {
				return []pmNode{d}, true
			}
		}
		node := pmNode{keyType: nodeCodeBlock}
		if code != "" {
			node[keyContent] = []any{pmNode{keyType: nodeText, nodeText: code}}
		}
		return []pmNode{node}, true
	case anyAtom(a, atom.Ul, atom.Ol):
		return []pmNode{c.list(n)}, true
	case anyAtom(a, atom.Table):
		return []pmNode{c.table(n)}, true
	case anyAtom(a, atom.Div, atom.Section, atom.Article, atom.Main, atom.Header, atom.Footer, atom.Aside, atom.Nav,
		atom.Figure, atom.Body):
		return c.blocks(n), true
	case anyAtom(a, atom.Script, atom.Style, atom.Head, atom.Title, atom.Template, atom.Noscript):
		return nil, true
	default:
		return nil, false
	}
}

// list converts a list, a to-do list when its items have checkboxes.
func (c *htmlConverter) list(n *html.Node) pmNode {
	var items []pmNode
	todo := false
	for li := n.FirstChild; li != nil; li = li.NextSibling {
		if li.DataAtom != atom.Li {
			continue
		}
		checkbox := findCheckbox(li)
		content := nonEmpty(c.blocks(li))
		if content[0][keyType] != nodeParagraph {
			content = append([]pmNode{paragraph(nil)}, content...)
		}
		node := container(nodeListItem, content)
		if checkbox != nil {
			todo = true
			node = container(nodeTaskItem, content)
			node[keyAttrs] = pmNode{attrChecked: hasAttr(checkbox, "checked")}
		}
		items = append(items, node)
	}
	if len(items) == 0 {
		items = []pmNode{container(nodeListItem, []pmNode{paragraph(nil)})}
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
	if n.DataAtom == atom.Ol {
		list := container(nodeOrderedList, items)
		if start, err := strconv.Atoi(attr(n, "start")); err == nil && start > 1 {
			list[keyAttrs] = pmNode{attrStart: start}
		}
		return list
	}
	return container(nodeBulletList, items)
}

// table converts a table, its rows wherever they are (thead, tbody).
func (c *htmlConverter) table(n *html.Node) pmNode {
	var rows []pmNode
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if child.DataAtom != atom.Tr {
				walk(child)
				continue
			}
			var cells []pmNode
			for cell := child.FirstChild; cell != nil; cell = cell.NextSibling {
				cellType := nodeTableCell
				switch a := cell.DataAtom; {
				case anyAtom(a, atom.Th):
					cellType = nodeTableHeader
				case anyAtom(a, atom.Td):
				default:
					continue
				}
				cells = append(cells, container(cellType, nonEmpty(c.blocks(cell))))
			}
			if len(cells) > 0 {
				rows = append(rows, container(nodeTableRow, cells))
			}
		}
	}
	walk(n)
	if len(rows) == 0 {
		rows = []pmNode{container(nodeTableRow, []pmNode{container(nodeTableCell, []pmNode{paragraph(nil)})})}
	}
	return container(nodeTable, rows)
}

// inline converts inline content, under marks.
func (c *htmlConverter) inline(n *html.Node, marks []pmNode) []pmNode {
	if n.Type == html.TextNode {
		return appendText(nil, collapseSpace(n.Data), marks)
	}
	if n.Type != html.ElementNode {
		return nil
	}
	switch a := n.DataAtom; {
	case anyAtom(a, atom.Br):
		return []pmNode{{keyType: nodeHardBreak}}
	case anyAtom(a, atom.Strong, atom.B):
		marks = withMark(marks, pmNode{keyType: markBold})
	case anyAtom(a, atom.Em, atom.I):
		marks = withMark(marks, pmNode{keyType: markItalic})
	case anyAtom(a, atom.U):
		marks = withMark(marks, pmNode{keyType: markUnderline})
	case anyAtom(a, atom.S, atom.Del, atom.Strike):
		marks = withMark(marks, pmNode{keyType: markStrike})
	case anyAtom(a, atom.Code):
		marks = withMark(marks, pmNode{keyType: markCode})
	case anyAtom(a, atom.A):
		marks = linkMarks(marks, attr(n, "href"))
	case anyAtom(a, atom.Img):
		target := attr(n, "src")
		label := attr(n, "alt")
		if label == "" {
			label = target
		}
		return appendText(nil, label, linkMarks(marks, target))
	case anyAtom(a, atom.Input, atom.Script, atom.Style):
		return nil
	default:
	}
	var out []pmNode
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if _, isBlock := c.block(child); isBlock && child.Type == html.ElementNode {
			out = appendText(out, " "+collapseSpace(textOf(child))+" ", marks)
			continue
		}
		out = appendInline(out, c.inline(child, marks))
	}
	return out
}

// findElement returns the first element of a kind under a node.
func findElement(n *html.Node, a atom.Atom) *html.Node {
	if n.Type == html.ElementNode && n.DataAtom == a {
		return n
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if found := findElement(child, a); found != nil {
			return found
		}
	}
	return nil
}

// findCheckbox returns the checkbox of a list item, not of a nested list.
func findCheckbox(n *html.Node) *html.Node {
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if child.DataAtom == atom.Ul || child.DataAtom == atom.Ol {
			continue
		}
		if child.DataAtom == atom.Input && strings.EqualFold(attr(child, "type"), "checkbox") {
			return child
		}
		if found := findCheckbox(child); found != nil {
			return found
		}
	}
	return nil
}

// textOf is the text under a node.
func textOf(n *html.Node) string {
	if n.Type == html.TextNode {
		return n.Data
	}
	var b strings.Builder
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		b.WriteString(textOf(child))
	}
	return b.String()
}

// isMermaid tells whether a pre element holds a Mermaid diagram: it, or
// the code element in it, has the class `mermaid` or `language-mermaid`
// (how Mermaid's docs and Markdown renderers write them).
func isMermaid(pre *html.Node) bool {
	nodes := []*html.Node{pre}
	for child := pre.FirstChild; child != nil; child = child.NextSibling {
		if child.DataAtom == atom.Code {
			nodes = append(nodes, child)
		}
	}
	for _, n := range nodes {
		for class := range strings.FieldsSeq(attr(n, "class")) {
			if strings.EqualFold(class, diagramMermaid) || strings.EqualFold(class, "language-"+diagramMermaid) {
				return true
			}
		}
	}
	return false
}

// attr is an attribute of an element.
func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

// hasAttr tells whether an element has an attribute.
func hasAttr(n *html.Node, key string) bool {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return true
		}
	}
	return false
}

// collapseSpace collapses runs of white space, as HTML renders them.
func collapseSpace(s string) string {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		if s != "" {
			return " "
		}
		return ""
	}
	out := strings.Join(fields, " ")
	if strings.TrimLeft(s, " \t\n\r") != s {
		out = " " + out
	}
	if strings.TrimRight(s, " \t\n\r") != s {
		out += " "
	}
	return out
}

// nonEmpty returns blocks, or an empty paragraph without any.
func nonEmpty(blocks []pmNode) []pmNode {
	if len(blocks) == 0 {
		return []pmNode{paragraph(nil)}
	}
	return blocks
}

// anyAtom tells whether an element is of one of some kinds.
func anyAtom(a atom.Atom, kinds ...atom.Atom) bool {
	return slices.Contains(kinds, a)
}
