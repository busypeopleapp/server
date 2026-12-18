package documents

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"

	"busypeople.tech/server/pkg/types"
)

// Problems [CheckBlocks] finds in a document's content.
const (
	// ContentUnknownNode is a node or mark type the schema does not know.
	ContentUnknownNode ContentProblem = "unknown_node"
	// ContentNotAllowed is a node or mark the document's profile leaves
	// out.
	ContentNotAllowed ContentProblem = "not_allowed"
	// ContentInvalidChildren is a node holding what it may not: the wrong
	// types, too few or too many.
	ContentInvalidChildren ContentProblem = "invalid_children"
	// ContentInvalidAttr is an attribute missing, unknown or invalid
	// (`Value` names it).
	ContentInvalidAttr ContentProblem = "invalid_attr"
	// ContentInvalidText is a text node without text, or text where none
	// goes.
	ContentInvalidText ContentProblem = "invalid_text"
)

// checker checks the blocks of a version against a profile, and gives
// every block node a unique id.
type checker struct {
	schema profileSchema
	ids    map[types.IDV7]struct{}
	// changed tells the node being checked got a new id somewhere.
	changed bool
}

// CheckBlocks checks a version's top-level blocks against a profile, at
// any depth: node and mark types, attributes, what each node holds. Every
// block node (and list or to-do item) gets an id: a missing one, or one
// already used in the version, is replaced by a fresh UUIDv7, the first
// use keeping it. Returns the blocks, their content rewritten where an id
// changed; a [*ContentError] naming the path of what is wrong otherwise.
func CheckBlocks(profile Profile, blocks []NewBlock) ([]NewBlock, error) {
	schema, ok := profileSchemas[profile]
	if !ok {
		return nil, &ContentError{Problem: ContentNotAllowed, Block: -1, Value: string(profile)}
	}
	c := &checker{schema: schema, ids: make(map[types.IDV7]struct{}, len(blocks))}
	out := make([]NewBlock, len(blocks))
	for idx, b := range blocks {
		node, err := decodeNode(b.Content)
		if err != nil {
			return nil, &ContentError{Problem: ContentInvalidBlock, Block: idx, Path: blockPath(idx)}
		}
		c.changed = false
		if b.ID.Valid {
			// The caller's id, when the content carries none.
			attrs, _ := node["attrs"].(map[string]any)
			if attrs == nil {
				attrs = map[string]any{}
				node["attrs"] = attrs
			}
			if attrs[BlockIDAttr] == nil {
				attrs[BlockIDAttr] = b.ID.IDV7.String()
				c.changed = true
			}
		}
		given := nodeID(node)
		if err = c.node(node, groupBlock, blockPath(idx), idx); err != nil {
			return nil, err
		}
		out[idx] = b
		id := nodeID(node)
		out[idx].ID = types.NewNullIDV7FromIDV7(&id)
		out[idx].givenID = id == given
		if c.changed {
			content, errMarshal := json.Marshal(node)
			if errMarshal != nil {
				return nil, fmt.Errorf("failed to encode block %d: %w", idx, errMarshal)
			}
			out[idx].Content = content
		}
	}
	return out, nil
}

// node checks a node expected in a group (or of a type) and what it holds.
func (c *checker) node(n map[string]any, expected, path string, block int) error {
	typ, _ := n["type"].(string)
	spec, known := nodeSpecs[typ]
	switch {
	case !known:
		return &ContentError{Problem: ContentUnknownNode, Block: block, Path: path, Value: typ}
	case !c.schema.nodes[typ]:
		return &ContentError{Problem: ContentNotAllowed, Block: block, Path: path, Value: typ}
	case expected != typ && expected != spec.group:
		return &ContentError{Problem: ContentInvalidChildren, Block: block, Path: path, Value: typ}
	}
	if typ == nodeText {
		return &ContentError{Problem: ContentInvalidText, Block: block, Path: path}
	}
	if err := c.attrs(n, spec, path, block); err != nil {
		return err
	}
	if typ == nodeWidget {
		attrs, _ := n["attrs"].(map[string]any)
		if key, ok := checkWidgetConfig(widgetSettings(attrs)); !ok {
			return &ContentError{Problem: ContentInvalidAttr, Block: block, Path: path, Value: key}
		}
	}
	if _, has := n[nodeText]; has {
		return &ContentError{Problem: ContentInvalidText, Block: block, Path: path}
	}
	if _, has := n[keyMarks]; has {
		return &ContentError{Problem: ContentNotAllowed, Block: block, Path: path, Value: keyMarks}
	}
	return c.children(n, spec.content, path, block)
}

// attrs checks a node's attributes, and gives it a unique id when it
// carries one.
func (c *checker) attrs(n map[string]any, spec nodeSpec, path string, block int) error {
	attrs, _ := n["attrs"].(map[string]any)
	if _, has := n["attrs"]; has && attrs == nil && n["attrs"] != nil {
		return &ContentError{Problem: ContentInvalidAttr, Block: block, Path: path, Value: "attrs"}
	}
	if key, ok := checkAttrValues(attrs, spec.attrs); !ok {
		return &ContentError{Problem: ContentInvalidAttr, Block: block, Path: path, Value: key}
	}
	raw := attrs[BlockIDAttr]
	if raw != nil {
		s, ok := raw.(string)
		if !ok {
			return &ContentError{Problem: ContentInvalidID, Block: block, Path: path, Value: fmt.Sprint(raw)}
		}
		if _, err := types.NewIDV7(s); err != nil {
			return &ContentError{Problem: ContentInvalidID, Block: block, Path: path, Value: s}
		}
	}
	if spec.id {
		c.uniqueID(n, attrs, raw)
	}
	return nil
}

// uniqueID gives a block node a fresh id when it has none, or one already
// used in the version.
func (c *checker) uniqueID(n, attrs map[string]any, raw any) {
	id, err := types.NewIDV7(fmt.Sprint(raw))
	if _, used := c.ids[id]; raw == nil || err != nil || used {
		id = types.NewIDV7Random()
		if attrs == nil {
			attrs = map[string]any{}
			n["attrs"] = attrs
		}
		attrs[BlockIDAttr] = id.String()
		c.changed = true
	}
	c.ids[id] = struct{}{}
}

// checkAttrValues checks attributes against their specs; returns the key
// at fault otherwise. A block id is allowed on any node.
func checkAttrValues(attrs map[string]any, specs map[string]attrSpec) (string, bool) {
	for key := range attrs {
		if _, ok := specs[key]; !ok && key != BlockIDAttr {
			return key, false
		}
	}
	for key, a := range specs {
		v := attrs[key]
		if (v == nil && a.required) || (v != nil && !a.check(v)) {
			return key, false
		}
	}
	return "", true
}

// children checks what a node holds against its content rule.
func (c *checker) children(n map[string]any, rule contentRule, path string, block int) error {
	raw, has := n["content"]
	list, isList := raw.([]any)
	if has && raw != nil && !isList {
		return &ContentError{Problem: ContentInvalidChildren, Block: block, Path: path}
	}
	switch {
	case rule.atom:
		if len(list) > 0 {
			return &ContentError{Problem: ContentInvalidChildren, Block: block, Path: path}
		}
		return nil
	case rule.inline:
		return c.inlineChildren(list, rule.textOnly, path, block)
	}
	if err := checkCount(rule, list, path, block); err != nil {
		return err
	}
	for idx, raw := range list {
		child, ok := raw.(map[string]any)
		childPath := fmt.Sprintf("%s.content[%d]", path, idx)
		if !ok {
			return &ContentError{Problem: ContentInvalidBlock, Block: block, Path: childPath}
		}
		expected := expectedChild(rule, idx, child)
		if err := c.node(child, expected, childPath, block); err != nil {
			return err
		}
	}
	return nil
}

// inlineChildren checks the text and inline nodes of a node; text only,
// without marks, when textOnly.
func (c *checker) inlineChildren(list []any, textOnly bool, path string, block int) error {
	for idx, raw := range list {
		child, ok := raw.(map[string]any)
		childPath := fmt.Sprintf("%s.content[%d]", path, idx)
		if !ok {
			return &ContentError{Problem: ContentInvalidBlock, Block: block, Path: childPath}
		}
		typ, _ := child["type"].(string)
		if typ != nodeText {
			if textOnly {
				return &ContentError{Problem: ContentInvalidChildren, Block: block, Path: childPath, Value: typ}
			}
			if err := c.node(child, groupInline, childPath, block); err != nil {
				return err
			}
			continue
		}
		if err := c.text(child, textOnly, childPath, block); err != nil {
			return err
		}
	}
	return nil
}

// text checks a text node and its marks.
func (c *checker) text(n map[string]any, noMarks bool, path string, block int) error {
	if s, ok := n[nodeText].(string); !ok || s == "" {
		return &ContentError{Problem: ContentInvalidText, Block: block, Path: path}
	}
	for key := range n {
		if key != "type" && key != nodeText && key != keyMarks {
			return &ContentError{Problem: ContentInvalidAttr, Block: block, Path: path, Value: key}
		}
	}
	raw, has := n[keyMarks]
	marks, isList := raw.([]any)
	if !has || raw == nil {
		return nil
	}
	if !isList || (noMarks && len(marks) > 0) {
		return &ContentError{Problem: ContentNotAllowed, Block: block, Path: path, Value: keyMarks}
	}
	return c.marks(marks, path, block)
}

// marks checks the marks of a text: known, allowed, once each, and code
// alone but for comment threads, which overlap anything.
func (c *checker) marks(marks []any, path string, block int) error {
	seen := make([]string, 0, len(marks))
	for _, rawMark := range marks {
		m, ok := rawMark.(map[string]any)
		if !ok {
			return &ContentError{Problem: ContentInvalidAttr, Block: block, Path: path, Value: keyMarks}
		}
		typ, err := c.mark(m, path, block)
		if err != nil {
			return err
		}
		if slices.Contains(seen, typ) {
			return &ContentError{Problem: ContentInvalidAttr, Block: block, Path: path, Value: typ}
		}
		seen = append(seen, typ)
	}
	if slices.Contains(seen, markCode) && slices.ContainsFunc(seen, func(t string) bool {
		return t != markCode && t != markComment
	}) {
		return &ContentError{Problem: ContentNotAllowed, Block: block, Path: path, Value: markCode}
	}
	return nil
}

// mark checks a mark; returns its type.
func (c *checker) mark(m map[string]any, path string, block int) (string, error) {
	typ, _ := m["type"].(string)
	spec, known := markSpecs[typ]
	switch {
	case !known:
		return "", &ContentError{Problem: ContentUnknownNode, Block: block, Path: path, Value: typ}
	case !c.schema.marks[typ]:
		return "", &ContentError{Problem: ContentNotAllowed, Block: block, Path: path, Value: typ}
	}
	attrs, _ := m["attrs"].(map[string]any)
	if key, ok := checkAttrValues(attrs, spec); !ok || attrs[BlockIDAttr] != nil {
		return "", &ContentError{Problem: ContentInvalidAttr, Block: block, Path: path, Value: typ + "." + key}
	}
	return typ, nil
}

// checkCount checks how many children a node holds.
func checkCount(rule contentRule, list []any, path string, block int) error {
	n := len(list)
	switch {
	case rule.sequence != nil && n != len(rule.sequence),
		n < rule.min,
		rule.max > 0 && n > rule.max:
		return &ContentError{Problem: ContentInvalidChildren, Block: block, Path: path}
	}
	return nil
}

// expectedChild is the type or group the child at idx must be.
func expectedChild(rule contentRule, idx int, child map[string]any) string {
	switch {
	case rule.sequence != nil:
		return rule.sequence[idx]
	case idx == 0 && rule.first != "":
		return rule.first
	}
	typ, _ := child["type"].(string)
	if slices.Contains(rule.children, typ) {
		return typ
	}
	if len(rule.children) == 1 {
		return rule.children[0]
	}
	// None of the allowed types: report it as the first one.
	return rule.children[0]
}

// decodeNode decodes a node, numbers kept as written.
func decodeNode(content json.RawMessage) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(content))
	dec.UseNumber()
	var node map[string]any
	if err := dec.Decode(&node); err != nil {
		return nil, err
	}
	if node == nil {
		return nil, ErrInvalidContent
	}
	return node, nil
}

// nodeID returns the id a checked block node carries.
func nodeID(n map[string]any) types.IDV7 {
	attrs, _ := n["attrs"].(map[string]any)
	id, _ := types.NewIDV7(fmt.Sprint(attrs[BlockIDAttr]))
	return id
}

// blockPath is the path of a top-level block.
func blockPath(idx int) string {
	return fmt.Sprintf("doc.content[%d]", idx)
}
