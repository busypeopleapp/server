package integration

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"
	"time"
)

// mentionPattern matches a member mention in a text: <@user id>.
var mentionPattern = regexp.MustCompile(
	`<@([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})>`,
)

// CommentDoc makes a comment's content (a ProseMirror document of the
// comment profile) from plain text: a paragraph per block of lines
// separated by an empty line, a line break per newline, and a member
// mention per <@user id>, as messages write them.
func CommentDoc(text string) json.RawMessage {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	paragraphs := make([]pmNode, 0, 1)
	for p := range strings.SplitSeq(text, "\n\n") {
		p = strings.Trim(p, "\n")
		if p == "" {
			continue
		}
		var inline []pmNode
		for n, line := range strings.Split(p, "\n") {
			if n > 0 {
				inline = append(inline, pmNode{Type: "hardBreak"})
			}
			inline = append(inline, inlineNodes(line)...)
		}
		paragraphs = append(paragraphs, pmNode{Type: "paragraph", Content: inline})
	}
	if len(paragraphs) == 0 {
		paragraphs = append(paragraphs, pmNode{Type: "paragraph"})
	}
	b, _ := json.Marshal(pmNode{Type: "doc", Content: paragraphs})
	return b
}

// NewID makes a new UUIDv7, such as the id of a message the client
// posts.
func NewID() string {
	var u [16]byte
	binary.BigEndian.PutUint64(u[:8], uint64(time.Now().UnixMilli())<<16)
	_, _ = rand.Read(u[6:])
	u[6] = u[6]&0x0f | 0x70
	u[8] = u[8]&0x3f | 0x80
	h := hex.EncodeToString(u[:])
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// pmNode is a ProseMirror node.
type pmNode struct {
	Type    string         `json:"type"`
	Attrs   map[string]any `json:"attrs,omitempty"`
	Text    string         `json:"text,omitempty"`
	Content []pmNode       `json:"content,omitempty"`
}

// inlineNodes are a line's text and member mentions.
func inlineNodes(line string) []pmNode {
	var out []pmNode
	last := 0
	for _, m := range mentionPattern.FindAllStringSubmatchIndex(line, -1) {
		if m[0] > last {
			out = append(out, pmNode{Type: "text", Text: line[last:m[0]]})
		}
		out = append(out, pmNode{Type: "mention", Attrs: map[string]any{
			"kind": "member", "id": strings.ToLower(line[m[2]:m[3]]),
		}})
		last = m[1]
	}
	if last < len(line) {
		out = append(out, pmNode{Type: "text", Text: line[last:]})
	}
	return out
}
