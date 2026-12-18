package documents

import (
	"encoding/json"
	"errors"
	"fmt"

	"busypeople.tech/server/pkg/types"
)

// ErrInvalidContent is returned for content that is not a ProseMirror doc
// of known blocks. It is a [*ContentError] telling what is wrong.
var ErrInvalidContent = errors.New("invalid document content")

// ContentProblem tells what is wrong with a ProseMirror doc.
type ContentProblem string

const (
	// ContentMissing is an empty body.
	ContentMissing ContentProblem = "missing"
	// ContentNotJSON is a body that is not JSON.
	ContentNotJSON ContentProblem = "not_json"
	// ContentNotDoc is JSON that is not a `doc` node.
	ContentNotDoc ContentProblem = "not_doc"
	// ContentInvalidBlock is a top-level node that is not a JSON object.
	ContentInvalidBlock ContentProblem = "invalid_block"
	// ContentUnknownBlock is a top-level node of an unknown type.
	ContentUnknownBlock ContentProblem = "unknown_block"
	// ContentInvalidID is a `busypeople.id` that is not a UUIDv7.
	ContentInvalidID ContentProblem = "invalid_id"
)

// ContentError is an [ErrInvalidContent]: the problem, the index of the
// top-level block, the path of the node and the value at fault when there
// is one.
type ContentError struct {
	Problem ContentProblem
	Block   int
	Value   string
	// Path locates the node at fault, as doc.content[3].content[0].
	Path string
}

// Error implements error.
func (e *ContentError) Error() string {
	return fmt.Sprintf("%s: %s (block %d, %s, %q)", ErrInvalidContent, e.Problem, e.Block, e.Path, e.Value)
}

// Unwrap returns [ErrInvalidContent].
func (e *ContentError) Unwrap() error {
	return ErrInvalidContent
}

// topNode is the minimal envelope needed to split a top-level
// ProseMirror node into a block. The full raw node is kept verbatim as the
// block's content, to round-trip to the editor unchanged.
type topNode struct {
	Type  string                     `json:"type"`
	Attrs map[string]json.RawMessage `json:"attrs,omitempty"`
}

// ParseProseMirror splits a ProseMirror doc (`{type: "doc", content:
// [...]}`) into one [NewBlock] per top-level node. A node's
// `attrs["busypeople.id"]`, when present, must be a UUIDv7: it is carried
// over to match the previous version's blocks. Returns a [*ContentError].
func ParseProseMirror(body json.RawMessage) ([]NewBlock, error) {
	if len(body) == 0 {
		return nil, &ContentError{Problem: ContentMissing, Block: -1}
	}
	var doc struct {
		Type    string            `json:"type"`
		Content []json.RawMessage `json:"content"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, &ContentError{Problem: ContentNotJSON, Block: -1}
	}
	if doc.Type != "doc" {
		return nil, &ContentError{Problem: ContentNotDoc, Block: -1, Value: doc.Type}
	}

	out := make([]NewBlock, 0, len(doc.Content))
	for idx, raw := range doc.Content {
		var node topNode
		if err := json.Unmarshal(raw, &node); err != nil {
			return nil, &ContentError{Problem: ContentInvalidBlock, Block: idx}
		}
		bt := BlockType(node.Type)
		if !bt.Valid() {
			return nil, &ContentError{Problem: ContentUnknownBlock, Block: idx, Value: node.Type}
		}
		nb := NewBlock{BlockType: bt, Content: raw}
		if rawID, ok := node.Attrs[BlockIDAttr]; ok {
			var idStr string
			if err := json.Unmarshal(rawID, &idStr); err != nil {
				return nil, &ContentError{Problem: ContentInvalidID, Block: idx, Value: string(rawID)}
			}
			id, err := types.NewIDV7(idStr)
			if err != nil {
				return nil, &ContentError{Problem: ContentInvalidID, Block: idx, Value: idStr}
			}
			nb.ID = types.NewNullIDV7FromIDV7(&id)
		}
		out = append(out, nb)
	}
	return out, nil
}

// BuildProseMirror reassembles the ProseMirror doc JSON of a version from
// its blocks, in order: each block's stored node becomes one entry of the
// doc's `content`.
func BuildProseMirror(blocks []Block) (json.RawMessage, error) {
	nodes := make([]json.RawMessage, 0, len(blocks))
	for _, b := range blocks {
		if len(b.Content) == 0 {
			// The domain rejects empty content when saving, but a stale
			// row would otherwise produce invalid JSON.
			return nil, fmt.Errorf("block %s has empty content", b.ID)
		}
		nodes = append(nodes, json.RawMessage(b.Content))
	}
	return json.Marshal(struct {
		Type    string            `json:"type"`
		Content []json.RawMessage `json:"content"`
	}{Type: "doc", Content: nodes})
}
