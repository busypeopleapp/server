package chats_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const formsProtocol = "../../../pkg/integration/forms/protocol/bot-forms-v1."

// The shared test cases of the forms agree with their JSON Schema, which the
// package's own checks do not read.
func Test_FormsProtocol_Schema(t *testing.T) {
	read := func(name string, out any) {
		raw, err := os.ReadFile(formsProtocol + name + ".json")
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(raw, out))
	}
	resolve := func(ref string) *jsonschema.Resolved {
		var s jsonschema.Schema
		read("schema", &s)
		s.Ref = ref
		r, err := s.Resolve(nil)
		require.NoError(t, err)
		return r
	}
	form, answer := resolve("#/$defs/form"), resolve("#/$defs/answer")

	var cases struct {
		Forms []struct {
			Name            string `json:"name"`
			Form            any    `json:"form"`
			RefusedBySchema bool   `json:"refused_by_schema"`
		} `json:"forms"`
		Values []struct {
			Name string `json:"name"`
			Form any    `json:"form"`
		} `json:"values"`
		Answers []struct {
			Name            string `json:"name"`
			Answer          any    `json:"answer"`
			RefusedBySchema bool   `json:"refused_by_schema"`
		} `json:"answers"`
	}
	read("cases", &cases)
	require.NotEmpty(t, cases.Forms)
	for _, c := range cases.Forms {
		assert.Equal(t, c.RefusedBySchema, form.Validate(c.Form) != nil, "form: %s", c.Name)
	}
	for _, c := range cases.Values {
		require.NoError(t, form.Validate(c.Form), "values: %s", c.Name)
	}
	for _, c := range cases.Answers {
		assert.Equal(t, c.RefusedBySchema, answer.Validate(c.Answer) != nil, "answer: %s", c.Name)
	}
}
