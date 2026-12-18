package caldav

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Namespaces of the properties served.
const (
	nsDAV    = "DAV:"
	nsCalDAV = "urn:ietf:params:xml:ns:caldav"
	nsCS     = "http://calendarserver.org/ns/"
	nsApple  = "http://apple.com/ns/ical/"
)

// prefixes are the prefixes the responses declare once, on their root.
var prefixes = map[string]string{nsDAV: "d", nsCalDAV: "c", nsCS: "cs", nsApple: "ic"}

// node is an element of a request body.
type node struct {
	name     xml.Name
	children []*node
	text     string
}

// child is the first child named `local` in `space`, or nil.
func (n *node) child(space, local string) *node {
	for _, c := range n.children {
		if c.name.Space == space && c.name.Local == local {
			return c
		}
	}
	return nil
}

// parseBody reads a request body into a tree; nil for an empty body.
func parseBody(r io.Reader) (*node, error) {
	dec := xml.NewDecoder(r)
	var stack []*node
	var root *node
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return root, nil
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := &node{name: t.Name}
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				parent.children = append(parent.children, n)
			} else if root == nil {
				root = n
			}
			stack = append(stack, n)
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].text += string(t)
			}
		}
	}
}

// requested are the properties a PROPFIND or REPORT asks for: nil means
// all of them (allprop, or no body).
func requested(body *node) []xml.Name {
	if body == nil {
		return nil
	}
	prop := body.child(nsDAV, "prop")
	if prop == nil {
		return nil
	}
	names := make([]xml.Name, 0, len(prop.children))
	for _, c := range prop.children {
		names = append(names, c.name)
	}
	return names
}

// response is a resource of a multistatus: its found properties (raw
// XML using the root's prefixes), those it does not have, or a status
// alone.
type response struct {
	href    string
	status  int
	found   []prop
	missing []xml.Name
}

type prop struct {
	name  xml.Name
	value string
}

// writeMultistatus writes a 207 Multi-Status, with a sync token when not
// empty.
func writeMultistatus(w http.ResponseWriter, responses []response, syncToken string) {
	var b bytes.Buffer
	b.WriteString(xml.Header)
	b.WriteString(`<d:multistatus xmlns:d="DAV:" xmlns:c="` + nsCalDAV + `" xmlns:cs="` + nsCS +
		`" xmlns:ic="` + nsApple + `">`)
	for _, r := range responses {
		b.WriteString("<d:response><d:href>")
		escape(&b, r.href)
		b.WriteString("</d:href>")
		if r.status != 0 {
			fmt.Fprintf(&b, "<d:status>%s</d:status>", statusLine(r.status))
		}
		if len(r.found) > 0 {
			b.WriteString("<d:propstat><d:prop>")
			for _, p := range r.found {
				element(&b, p.name, p.value)
			}
			fmt.Fprintf(&b, "</d:prop><d:status>%s</d:status></d:propstat>", statusLine(http.StatusOK))
		}
		if len(r.missing) > 0 {
			b.WriteString("<d:propstat><d:prop>")
			for _, n := range r.missing {
				element(&b, n, "")
			}
			fmt.Fprintf(&b, "</d:prop><d:status>%s</d:status></d:propstat>", statusLine(http.StatusNotFound))
		}
		b.WriteString("</d:response>")
	}
	if syncToken != "" {
		b.WriteString("<d:sync-token>")
		escape(&b, syncToken)
		b.WriteString("</d:sync-token>")
	}
	b.WriteString("</d:multistatus>")
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write(b.Bytes())
}

// writeError writes a DAV error with its precondition, like
// valid-sync-token or need-privileges.
func writeError(w http.ResponseWriter, status int, condition string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	var b bytes.Buffer
	b.WriteString(xml.Header + `<d:error xmlns:d="DAV:"><d:`)
	b.WriteString(condition)
	b.WriteString(`/></d:error>`)
	_, _ = w.Write(b.Bytes())
}

// element writes an element, with the root's prefix of its namespace or a
// namespace of its own.
func element(b *bytes.Buffer, name xml.Name, value string) {
	tag, decl := name.Local, ""
	if p, ok := prefixes[name.Space]; ok {
		tag = p + ":" + name.Local
	} else if name.Space != "" {
		tag, decl = "x:"+name.Local, ` xmlns:x="`+escapeString(name.Space)+`"`
	}
	b.WriteByte('<')
	b.WriteString(tag)
	b.WriteString(decl)
	if value == "" {
		b.WriteString("/>")
		return
	}
	b.WriteByte('>')
	b.WriteString(value)
	b.WriteString("</")
	b.WriteString(tag)
	b.WriteByte('>')
}

func escape(b *bytes.Buffer, s string) {
	_ = xml.EscapeText(b, []byte(s))
}

func escapeString(s string) string {
	var b bytes.Buffer
	escape(&b, s)
	return b.String()
}

// href is the XML of an href element.
func href(path string) string {
	return "<d:href>" + escapeString(path) + "</d:href>"
}

func statusLine(code int) string {
	return fmt.Sprintf("HTTP/1.1 %d %s", code, http.StatusText(code))
}

// is tells whether a name is `local` in `space`.
func is(n xml.Name, space, local string) bool {
	return n.Space == space && strings.EqualFold(n.Local, local)
}
