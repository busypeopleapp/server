package docexport

import (
	"regexp"
	"slices"
	"strings"

	"github.com/wyatt915/treeblood"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// mathElements are the MathML elements kept from a conversion.
var mathElements = []string{
	"math", "semantics", "annotation", "mrow", "mi", "mn", "mo", "ms", "mtext", "mspace", "msup", "msub",
	"msubsup", "mfrac", "msqrt", "mroot", "mover", "munder", "munderover", "mtable", "mtr", "mtd", "mstyle",
	"mpadded", "mphantom", "menclose", "merror", "mmultiscripts", "mprescripts", "none",
}

// mathAttributes are the MathML attributes kept, with the pattern their
// value must match.
var mathAttributes = map[string]*regexp.Regexp{
	"display":        regexp.MustCompile(`^(block|inline)$`),
	"mathvariant":    regexp.MustCompile(`^[a-z-]+$`),
	"mathcolor":      regexp.MustCompile(`^(#[0-9a-fA-F]{3,8}|[a-zA-Z]+)$`),
	"mathbackground": regexp.MustCompile(`^(#[0-9a-fA-F]{3,8}|[a-zA-Z]+)$`),
	"displaystyle":   regexp.MustCompile(`^(true|false)$`),
	"scriptlevel":    regexp.MustCompile(`^[+-]?[0-9]$`),
	"stretchy":       regexp.MustCompile(`^(true|false)$`),
	"form":           regexp.MustCompile(`^(prefix|infix|postfix)$`),
	"fence":          regexp.MustCompile(`^(true|false)$`),
	"separator":      regexp.MustCompile(`^(true|false)$`),
	"largeop":        regexp.MustCompile(`^(true|false)$`),
	"movablelimits":  regexp.MustCompile(`^(true|false)$`),
	"accent":         regexp.MustCompile(`^(true|false)$`),
	"accentunder":    regexp.MustCompile(`^(true|false)$`),
	"lspace":         regexp.MustCompile(`^[0-9.]+(em|ex|px|pt|mu)?$`),
	"rspace":         regexp.MustCompile(`^[0-9.]+(em|ex|px|pt|mu)?$`),
	"width":          regexp.MustCompile(`^[0-9.]+(em|ex|px|pt|%)?$`),
	"height":         regexp.MustCompile(`^[0-9.]+(em|ex|px|pt|%)?$`),
	"depth":          regexp.MustCompile(`^[0-9.]+(em|ex|px|pt|%)?$`),
	"linethickness":  regexp.MustCompile(`^[0-9.]+(em|ex|px|pt|%)?$`),
	"notation":       regexp.MustCompile(`^[a-z ]+$`),
	"columnalign":    regexp.MustCompile(`^[a-z ]+$`),
	"rowspacing":     regexp.MustCompile(`^[0-9.a-z ]+$`),
	"columnspacing":  regexp.MustCompile(`^[0-9.a-z ]+$`),
	"encoding":       regexp.MustCompile(`^application/x-tex$`),
}

// mathML converts LaTeX to MathML, display (a block) or inline; false when
// it is not valid LaTeX. The conversion's output is rebuilt from MathML
// elements and attributes only: what the LaTeX holds (`\text`, `\color`)
// never becomes HTML.
func mathML(latex string, display bool) (string, bool) {
	convert := treeblood.InlineStyle
	if display {
		convert = treeblood.DisplayStyle
	}
	raw, err := convert(latex, nil)
	if err != nil || raw == "" {
		return "", false
	}
	nodes, err := html.ParseFragment(strings.NewReader(raw), &html.Node{
		Type: html.ElementNode, Data: "body", DataAtom: atom.Body,
	})
	if err != nil {
		return "", false
	}
	var b strings.Builder
	for _, n := range nodes {
		writeMath(&b, n)
	}
	out := strings.TrimSpace(b.String())
	return out, strings.HasPrefix(out, "<math")
}

// writeMath writes a node of a conversion, keeping MathML elements and
// attributes and escaping all text; other elements are left out, their
// text kept.
func writeMath(b *strings.Builder, n *html.Node) {
	switch n.Type {
	case html.TextNode:
		// The conversion's indentation aside.
		if strings.TrimSpace(n.Data) != "" {
			b.WriteString(html.EscapeString(n.Data))
		}
		return
	case html.ElementNode:
	case html.ErrorNode, html.DocumentNode, html.CommentNode, html.DoctypeNode, html.RawNode:
		return
	}
	keep := n.Namespace == "math" && slices.Contains(mathElements, n.Data)
	if keep {
		writeAll(b, "<", n.Data)
		for _, a := range n.Attr {
			if pattern, ok := mathAttributes[a.Key]; ok && a.Namespace == "" && pattern.MatchString(a.Val) {
				writeAll(b, " ", a.Key, "=\"", html.EscapeString(a.Val), "\"")
			}
		}
		b.WriteString(">")
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		writeMath(b, c)
	}
	if keep {
		writeAll(b, "</", n.Data, ">")
	}
}
