package api_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"busypeople.tech/server/pkg/api"
)

func TestOpenAPI(t *testing.T) {
	doc := api.OpenAPI()
	if !bytes.HasPrefix(doc, []byte("openapi: 3.")) {
		t.Fatalf("not an OpenAPI 3 document in YAML: %.40q", doc)
	}
	if want := "    version: " + api.Version + "\n"; !strings.Contains(infoBlock(doc), want) {
		t.Errorf("info.version is not %s:\n%s", api.Version, infoBlock(doc))
	}
	// A copy: changing it changes nothing.
	doc[0] = 'X'
	if api.OpenAPI()[0] != 'o' {
		t.Error("OpenAPI returns the embedded document, not a copy")
	}
}

func TestOpenAPIJSON(t *testing.T) {
	doc := api.OpenAPIJSON()
	var head struct {
		OpenAPI string `json:"openapi"`
		Info    struct {
			Version string `json:"version"`
		} `json:"info"`
		Paths map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(doc, &head); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if !strings.HasPrefix(head.OpenAPI, "3.") {
		t.Errorf("openapi %q, want 3.x", head.OpenAPI)
	}
	if head.Info.Version != api.Version {
		t.Errorf("info.version %q, want %s", head.Info.Version, api.Version)
	}
	if len(head.Paths) == 0 {
		t.Fatal("no paths")
	}
	doc[0] = 'X'
	if api.OpenAPIJSON()[0] != '{' {
		t.Error("OpenAPIJSON returns the embedded document, not a copy")
	}
}

// The JSON form is the YAML one: the same paths, in the same order, which
// clients show.
func TestOpenAPIJSON_sameOrder(t *testing.T) {
	fromYAML := yamlPaths(t, api.OpenAPI())
	fromJSON := jsonPaths(t, api.OpenAPIJSON())
	if len(fromYAML) < 100 {
		t.Fatalf("only %d paths read in the YAML", len(fromYAML))
	}
	if !slices.Equal(fromYAML, fromJSON) {
		for i := range min(len(fromYAML), len(fromJSON)) {
			if fromYAML[i] != fromJSON[i] {
				t.Fatalf("path %d: %s in the YAML, %s in the JSON", i, fromYAML[i], fromJSON[i])
			}
		}
		t.Fatalf("%d paths in the YAML, %d in the JSON", len(fromYAML), len(fromJSON))
	}
}

// infoBlock is the document's info mapping, as written.
func infoBlock(doc []byte) string {
	_, rest, _ := bytes.Cut(doc, []byte("\ninfo:\n"))
	var b strings.Builder
	for line := range strings.Lines(string(rest)) {
		if !strings.HasPrefix(line, " ") {
			break
		}
		b.WriteString(line)
	}
	return b.String()
}

// yamlPaths reads the keys of the YAML document's paths, in order: the
// lines indented once under paths.
func yamlPaths(t *testing.T, doc []byte) []string {
	t.Helper()
	var paths []string
	in := false
	s := bufio.NewScanner(bytes.NewReader(doc))
	s.Buffer(nil, 1<<20)
	for s.Scan() {
		line := s.Text()
		switch {
		case line == "paths:":
			in = true
		case in && line != "" && !strings.HasPrefix(line, " "):
			// The next top-level key; a blank line is inside a multi-line
			// string.
			return paths
		case in && strings.HasPrefix(line, "    /"):
			paths = append(paths, strings.TrimSuffix(strings.TrimPrefix(line, "    "), ":"))
		}
	}
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
	return paths
}

// jsonPaths reads the keys of the JSON document's paths, in order.
func jsonPaths(t *testing.T, doc []byte) []string {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(doc))
	if _, err := dec.Token(); err != nil { // {
		t.Fatal(err)
	}
	for {
		key, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		if key != "paths" {
			var skip json.RawMessage
			if err = dec.Decode(&skip); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if _, err = dec.Token(); err != nil { // {
			t.Fatal(err)
		}
		var paths []string
		for dec.More() {
			path, errPath := dec.Token()
			if errPath != nil {
				t.Fatal(errPath)
			}
			paths = append(paths, path.(string))
			var skip json.RawMessage
			if err = dec.Decode(&skip); err != nil && !errors.Is(err, io.EOF) {
				t.Fatal(err)
			}
		}
		return paths
	}
}
