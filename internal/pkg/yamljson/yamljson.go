// Package yamljson converts a YAML document to compact JSON, keeping the
// order of its mappings' keys, which decoding into Go maps would lose: the
// OpenAPI document of pkg/api is shipped in both forms, its routes and
// fields in the same order.
package yamljson

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// ErrUnsupported is a YAML construct with no JSON form: a merge key, a
// non-scalar mapping key, a float that is not finite, or an integer written
// in another base (hexadecimal, octal) that does not fit 64 bits.
var ErrUnsupported = errors.New("no JSON form")

// Convert converts a YAML document to compact JSON, mappings' keys in the
// document's order. Scalars keep their resolved type: a quoted "200" is a
// string, a plain 200 a number. Aliases are expanded.
func Convert(doc []byte) ([]byte, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(doc, &root); err != nil {
		return nil, fmt.Errorf("failed to read the YAML document: %w", err)
	}
	var buf bytes.Buffer
	if len(root.Content) == 0 {
		buf.WriteString("null")
		return buf.Bytes(), nil
	}
	if err := write(&buf, root.Content[0]); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// jsonNumber matches the numbers JSON writes as they are.
var jsonNumber = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)

// write writes a node as JSON.
func write(buf *bytes.Buffer, n *yaml.Node) error {
	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) == 0 {
			buf.WriteString("null")
			return nil
		}
		return write(buf, n.Content[0])
	case yaml.AliasNode:
		return write(buf, n.Alias)
	case yaml.MappingNode:
		return writeMapping(buf, n)
	case yaml.SequenceNode:
		buf.WriteByte('[')
		for i, item := range n.Content {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := write(buf, item); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
		return nil
	case yaml.ScalarNode:
		return writeScalar(buf, n)
	}
	return fmt.Errorf("line %d: node of kind %d: %w", n.Line, n.Kind, ErrUnsupported)
}

// writeMapping writes a mapping as an object, its keys in order.
func writeMapping(buf *bytes.Buffer, n *yaml.Node) error {
	buf.WriteByte('{')
	for i := 0; i+1 < len(n.Content); i += 2 {
		key, value := n.Content[i], n.Content[i+1]
		if key.Kind != yaml.ScalarNode {
			return fmt.Errorf("line %d: a mapping key that is not a scalar: %w", key.Line, ErrUnsupported)
		}
		if key.ShortTag() == "!!merge" {
			return fmt.Errorf("line %d: a merge key: %w", key.Line, ErrUnsupported)
		}
		if i > 0 {
			buf.WriteByte(',')
		}
		writeString(buf, key.Value)
		buf.WriteByte(':')
		if err := write(buf, value); err != nil {
			return err
		}
	}
	buf.WriteByte('}')
	return nil
}

// writeScalar writes a scalar as its resolved type.
func writeScalar(buf *bytes.Buffer, n *yaml.Node) error {
	switch n.ShortTag() {
	case "!!null":
		buf.WriteString("null")
	case "!!bool":
		var b bool
		if err := n.Decode(&b); err != nil {
			return fmt.Errorf("line %d: %w", n.Line, err)
		}
		buf.WriteString(strconv.FormatBool(b))
	case "!!int":
		// Decimal digits are a JSON number as they are, whatever their size
		// (an OpenAPI maximum such as 9223372036854776000).
		if jsonNumber.MatchString(n.Value) {
			buf.WriteString(n.Value)
			return nil
		}
		var i int64
		if err := n.Decode(&i); err != nil {
			return fmt.Errorf("line %d: integer %q: %w", n.Line, n.Value, ErrUnsupported)
		}
		buf.WriteString(strconv.FormatInt(i, 10))
	case "!!float":
		if jsonNumber.MatchString(n.Value) {
			buf.WriteString(n.Value)
			return nil
		}
		var f float64
		if err := n.Decode(&f); err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
			return fmt.Errorf("line %d: float %q: %w", n.Line, n.Value, ErrUnsupported)
		}
		buf.WriteString(strconv.FormatFloat(f, 'g', -1, 64))
	default:
		writeString(buf, n.Value)
	}
	return nil
}

// writeString writes a JSON string, without escaping <, > and & as
// encoding/json does by default.
func writeString(buf *bytes.Buffer, s string) {
	var out strings.Builder
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s) // A string always encodes.
	buf.WriteString(strings.TrimSuffix(out.String(), "\n"))
}
