// Package licences holds the third-party packages the server ships, with
// their licence texts, embedded at build time. See README.md.
package licences

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// ErrNotGenerated is returned when the binary was built without the list.
var ErrNotGenerated = errors.New("no licences embedded (missing make generate?)")

// Licence is a third-party package shipped, with its licence.
type Licence struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	// Licence is an SPDX expression (MIT, Apache-2.0 AND BSD-3-Clause).
	Licence string `json:"licence"`
	// Source is where to get the package; empty when unknown.
	Source string `json:"source"`
	// Modification is what we changed in it; empty when nothing.
	Modification string `json:"modification"`
	// Text is the licence, then the NOTICE when there is one.
	Text string `json:"text"`
}

// data is the list, encoded with [Encode]; set by licences.gen.go. Without
// that file the package still compiles, so that the generator can list what
// the server imports.
var data string

// All are the packages shipped, sorted by name then version.
func All() ([]Licence, error) {
	if data == "" {
		return nil, ErrNotGenerated
	}
	return Decode(data)
}

// Sort sorts packages by name, whatever its case, then by version.
func Sort(list []Licence) {
	slices.SortFunc(list, func(a, b Licence) int {
		return cmp.Or(
			strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)),
			strings.Compare(a.Name, b.Name),
			strings.Compare(a.Version, b.Version),
		)
	})
}

// Encode is the form a list is embedded in: JSON, compressed, in base64.
func Encode(list []Licence) (string, error) {
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return "", fmt.Errorf("failed to compress the licences: %w", err)
	}
	if err = json.NewEncoder(zw).Encode(list); err != nil {
		return "", fmt.Errorf("failed to encode the licences: %w", err)
	}
	if err = zw.Close(); err != nil {
		return "", fmt.Errorf("failed to compress the licences: %w", err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// Decode reads a list written by [Encode].
func Decode(encoded string) ([]Licence, error) {
	zr, err := gzip.NewReader(base64.NewDecoder(base64.StdEncoding, strings.NewReader(encoded)))
	if err != nil {
		return nil, fmt.Errorf("failed to read the licences: %w", err)
	}
	var list []Licence
	if err = json.NewDecoder(zr).Decode(&list); err != nil {
		return nil, fmt.Errorf("failed to decode the licences: %w", err)
	}
	return list, nil
}
