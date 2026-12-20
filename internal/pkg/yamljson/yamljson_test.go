package yamljson_test

import (
	"encoding/json"
	"errors"
	"testing"

	"go.yaml.in/yaml/v3"

	"busypeople.tech/server/internal/pkg/yamljson"
)

func TestConvert(t *testing.T) {
	for name, tt := range map[string]struct {
		in, want string
	}{
		"keys in the document's order": {
			"zeta: 1\nalpha: 2\nmid: 3\n",
			`{"zeta":1,"alpha":2,"mid":3}`,
		},
		"nested mappings and sequences": {
			"paths:\n  /b:\n    get: {}\n  /a:\n    post:\n      tags: [x, y]\n",
			`{"paths":{"/b":{"get":{}},"/a":{"post":{"tags":["x","y"]}}}}`,
		},
		"scalars keep their resolved type": {
			"s: \"200\"\ni: 200\nf: 1.5\ne: 1e3\nb: true\nn: null\nt: ~\nplain: hello world\n",
			`{"s":"200","i":200,"f":1.5,"e":1e3,"b":true,"n":null,"t":null,"plain":"hello world"}`,
		},
		"numbers as mapping keys are strings": {
			"responses:\n  200:\n    description: OK\n  \"404\":\n    description: Not found\n",
			`{"responses":{"200":{"description":"OK"},"404":{"description":"Not found"}}}`,
		},
		"strings escaped for JSON, not for HTML": {
			"d: |\n  line \"one\" <b> & co\n  tab\there\n",
			`{"d":"line \"one\" <b> & co\ntab\there\n"}`,
		},
		"aliases expanded": {
			"a: &x {k: v}\nb: *x\n",
			`{"a":{"k":"v"},"b":{"k":"v"}}`,
		},
		"integers past 64 bits kept as written": {
			"max: 9223372036854776000\nhex: 0x1F\n",
			`{"max":9223372036854776000,"hex":31}`,
		},
		"an empty document is null": {"", `null`},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := yamljson.Convert([]byte(tt.in))
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
			if !json.Valid(got) {
				t.Errorf("invalid JSON: %s", got)
			}
		})
	}
}

func TestConvert_sameValues(t *testing.T) {
	in := []byte("openapi: 3.0.3\ninfo:\n  title: T\n  version: v1.2.3\npaths:\n  /x/{id}:\n    get:\n" +
		"      parameters:\n        - name: id\n          in: path\n          required: true\n" +
		"      responses:\n        \"200\":\n          description: OK\n")
	got, err := yamljson.Convert(in)
	if err != nil {
		t.Fatal(err)
	}
	var fromYAML, fromJSON any
	if err = yaml.Unmarshal(in, &fromYAML); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(got, &fromJSON); err != nil {
		t.Fatal(err)
	}
	// Re-encoded with encoding/json, both read the same: keys sorted, the
	// same values.
	a, _ := json.Marshal(fromYAML)
	b, _ := json.Marshal(fromJSON)
	if string(a) != string(b) {
		t.Errorf("values differ:\nYAML %s\nJSON %s", a, b)
	}
}

func TestConvert_unsupported(t *testing.T) {
	for name, in := range map[string]string{
		"a merge key":              "base: &b {k: v}\nx:\n  <<: *b\n",
		"a sequence as a key":      "? [a, b]\n: v\n",
		"an infinite float":        "f: .inf\n",
		"not a number, as a float": "f: .nan\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := yamljson.Convert([]byte(in)); !errors.Is(err, yamljson.ErrUnsupported) {
				t.Errorf("error %v, want ErrUnsupported", err)
			}
		})
	}
	if _, err := yamljson.Convert([]byte("a: [unclosed\n")); err == nil {
		t.Error("invalid YAML: no error")
	}
}
