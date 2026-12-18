package types

import (
	"bytes"
	"encoding/json"
)

// Patch is a field of a partial-update (PATCH) payload that tells apart
// the three states JSON can express:
//
//   - key absent → Set is false: leave the field unchanged
//   - `null`     → Set is true, Value is nil: clear the field
//   - a value    → Set is true, Value points to it: set the field
//
// encoding/json only calls UnmarshalJSON when the key is present, which
// is what lets an absent key be told from an explicit null.
type Patch[T any] struct {
	Set   bool
	Value *T
}

// UnmarshalJSON implements [json.Unmarshaler].
func (p *Patch[T]) UnmarshalJSON(data []byte) error {
	p.Set = true
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		p.Value = nil
		return nil
	}
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	p.Value = &v
	return nil
}

// Clear reports whether the patch explicitly clears the field (`null`).
func (p Patch[T]) Clear() bool {
	return p.Set && p.Value == nil
}
