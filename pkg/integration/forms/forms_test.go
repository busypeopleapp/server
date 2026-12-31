package forms_test

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"busypeople.tech/server/pkg/integration/forms"
)

// cases are the test cases every app shares.
type cases struct {
	Forms []struct {
		Name     string          `json:"name"`
		Form     json.RawMessage `json:"form"`
		Problems []string        `json:"problems"`
	} `json:"forms"`
	Values []struct {
		Name     string                  `json:"name"`
		Form     json.RawMessage         `json:"form"`
		Button   string                  `json:"button"`
		Values   json.RawMessage         `json:"values"`
		Now      time.Time               `json:"now"`
		Expected map[string]any          `json:"expected"`
		Fields   map[string][]forms.Rule `json:"fields"`
	} `json:"values"`
	Answers []struct {
		Name     string          `json:"name"`
		Answer   json.RawMessage `json:"answer"`
		Problems []string        `json:"problems"`
	} `json:"answers"`
}

func readJSON(t *testing.T, name string, out any) {
	t.Helper()
	raw, err := os.ReadFile("protocol/" + name)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, out); err != nil {
		t.Fatal(err)
	}
}

// checkProblems compares the fields named by an error with those expected.
func checkProblems(t *testing.T, err error, want []string) {
	t.Helper()
	if len(want) == 0 {
		if err != nil {
			t.Fatalf("refused: %v", err)
		}
		return
	}
	invalid, ok := errors.AsType[*forms.InvalidError](err)
	if !ok {
		t.Fatalf("not refused: %v", err)
	}
	got := make([]string, 0, len(invalid.Problems))
	for _, p := range invalid.Problems {
		field, _, _ := strings.Cut(p, ": ")
		got = append(got, field)
	}
	if !slices.Equal(got, want) {
		t.Errorf("problems %q, want the fields %q", invalid.Problems, want)
	}
}

func TestCases(t *testing.T) {
	var c cases
	readJSON(t, "bot-forms-v1.cases.json", &c)
	for _, one := range c.Forms {
		t.Run("form/"+one.Name, func(t *testing.T) {
			f, err := forms.Parse(one.Form, forms.MaxFormSize)
			checkProblems(t, err, one.Problems)
			if err != nil {
				return
			}
			if err = f.Validate(); err != nil {
				t.Errorf("refused once written again: %v", err)
			}
		})
	}
	for _, one := range c.Values {
		t.Run("values/"+one.Name, func(t *testing.T) {
			f, err := forms.Parse(one.Form, forms.MaxFormSize)
			if err != nil {
				t.Fatal(err)
			}
			s := forms.Submission{Button: one.Button, Values: one.Values, Now: one.Now}
			checkValues(t, *f, s, one.Expected, one.Fields)
			// As the server does: stored, then read again.
			raw, err := json.Marshal(f)
			if err != nil {
				t.Fatal(err)
			}
			var stored forms.Form
			if err = json.Unmarshal(raw, &stored); err != nil {
				t.Fatal(err)
			}
			checkValues(t, stored, s, one.Expected, one.Fields)
		})
	}
	for _, one := range c.Answers {
		t.Run("answer/"+one.Name, func(t *testing.T) {
			_, err := forms.ParseAnswer(one.Answer)
			checkProblems(t, err, one.Problems)
		})
	}
}

// checkValues checks a submission: the rules broken, or the values given.
func checkValues(
	t *testing.T, form forms.Form, s forms.Submission, expected map[string]any, broken map[string][]forms.Rule,
) {
	t.Helper()
	res, err := form.Check(s)
	if err != nil {
		t.Fatal(err)
	}
	if broken != nil {
		if !reflect.DeepEqual(res.Broken, broken) {
			t.Errorf("broken %v, want %v", res.Broken, broken)
		}
		return
	}
	if len(res.Broken) > 0 {
		t.Errorf("broken %v, want none", res.Broken)
	}
	got, _ := json.Marshal(res.Values)
	want, _ := json.Marshal(expected)
	if string(got) != string(want) {
		t.Errorf("values %s, want %s", got, want)
	}
}

func TestExamples(t *testing.T) {
	var examples map[string]json.RawMessage
	readJSON(t, "bot-forms-v1.examples.json", &examples)
	for name, raw := range examples {
		var err error
		if name == "step1" || name == "task" {
			_, err = forms.Parse(raw, forms.MaxFormSize)
		} else {
			_, err = forms.ParseAnswer(raw)
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestForm(t *testing.T) {
	text := func(s string) forms.Text { return forms.Text{"en_US": s} }
	f := forms.Form{
		Title: text("Refuse"), Context: "request-318",
		Groups: []forms.Group{{Items: []forms.Item{
			{Type: forms.TypeMultiline, ID: "reason", Label: text("Reason"), Rules: &forms.Rules{MaxLength: new(5)}},
			{Type: forms.TypeChat, ID: "chat", Label: text("Chat")},
			{Type: forms.TypeMember, ID: "who", Label: text("Who"), VisibleIf: &forms.Condition{
				Input: "reason", Filled: new(true),
			}},
			{Type: forms.TypeSubmit, ID: "refuse", Label: text("Refuse"), VisibleIf: &forms.Condition{
				Input: "reason", Filled: new(true),
			}},
		}}},
	}
	if err := f.Validate(); err != nil {
		t.Fatal(err)
	}
	if f.ForApp().Context != "" || f.Context == "" {
		t.Error("the apps get the context, or the form lost it")
	}
	if got := f.Pickers(); !slices.Equal(got, []forms.ItemType{forms.TypeChat, forms.TypeMember}) {
		t.Errorf("pickers %v", got)
	}
	if got := f.Shown([]byte(`{}`)); got["who"] || !got["chat"] {
		t.Errorf("shown %v", got)
	}

	check := func(button, values string) (*forms.Result, error) {
		return f.Check(forms.Submission{Button: button, Values: []byte(values), Now: time.Now()})
	}
	if _, err := check("refuse", `{}`); !errors.Is(err, forms.ErrNoSuchButton) {
		t.Errorf("a hidden button: %v", err)
	}
	if _, err := check("other", `{"reason": "x"}`); !errors.Is(err, forms.ErrNoSuchButton) {
		t.Errorf("no such button: %v", err)
	}
	for _, values := range []string{`[]`, `{`, `{} {}`, `"` + strings.Repeat("a", forms.MaxValuesSize) + `"`} {
		if _, err := check("refuse", values); !errors.Is(err, forms.ErrInvalidValues) {
			t.Errorf("wrong values: %v", err)
		}
	}
	const chat = "01A2B1F0-41C2-7D10-8F6E-2B9D1C0A7E55"
	res, err := check("refuse", `{"reason": "x", "chat": "`+chat+`"}`)
	if err != nil {
		t.Fatal(err)
	}
	want := []forms.Picked{{Input: "chat", Type: forms.TypeChat, IDs: []string{strings.ToLower(chat)}}}
	if !reflect.DeepEqual(res.Picked, want) {
		t.Errorf("picked %v", res.Picked)
	}

	if _, err = forms.Parse([]byte(strings.Repeat(" ", 10)), 5); err == nil {
		t.Error("a form too big is taken")
	}
	f.Groups[0].Items[0].Placeholder, f.Groups[0].Items[0].Multiple = forms.Text{"fr_FR": "Motif"}, true
	invalid, ok := errors.AsType[*forms.InvalidError](f.Validate())
	if !ok || len(invalid.Problems) != 2 {
		t.Errorf("problems %v", invalid)
	}
}

// A form at the limit stays valid however its JSON is written.
func TestFormSize(t *testing.T) {
	f := forms.Form{Title: forms.Text{"en_US": "Big"}, Groups: []forms.Group{{Items: []forms.Item{
		{Type: forms.TypeSubmit, ID: "ok", Label: forms.Text{"en_US": "OK"}},
	}}}}
	for len(f.Groups) < 16 {
		f.Groups = append(f.Groups, forms.Group{Items: []forms.Item{
			{Type: forms.TypeInfo, Text: forms.Text{"en_US": strings.Repeat("<", 4000)}},
		}})
	}
	raw, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	short := strings.ReplaceAll(string(raw), `\u003c`, "<")
	if len(short) > forms.MaxFormSize || len(raw) <= forms.MaxFormSize {
		t.Fatalf("the form has %d bytes, %d escaped", len(short), len(raw))
	}
	for name, one := range map[string]string{"short": short, "escaped": string(raw)} {
		if _, err = forms.Parse([]byte(one), forms.MaxFormSize); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if _, err = forms.ParseAnswer([]byte(`{"submission":1,"result":"form","form":` + one + `}`)); err != nil {
			t.Errorf("%s, in an answer: %v", name, err)
		}
	}
	if err = f.Validate(); err != nil {
		t.Error(err)
	}
	f.Groups = append(f.Groups, f.Groups[1], f.Groups[1])
	if err = f.Validate(); err == nil {
		t.Error("a form too big is taken")
	}
	if raw, err = json.Marshal(f); err != nil {
		t.Fatal(err)
	}
	if _, err = forms.ParseAnswer([]byte(`{"submission":1,"result":"form","form":` + string(raw) + `}`)); err == nil {
		t.Error("a form too big is taken in an answer")
	}
}

func TestVisible(t *testing.T) {
	text := func(s string) forms.Text { return forms.Text{"en_US": s} }
	filled := &forms.Condition{Input: "why", Filled: new(true)}
	f := forms.Form{Title: text("Ask"), Groups: []forms.Group{
		{Items: []forms.Item{
			{Type: forms.TypeText, ID: "why", Label: text("Why")},
			{Type: forms.TypeInfo, Text: text("Thanks"), VisibleIf: filled},
		}},
		{VisibleIf: filled, Items: []forms.Item{{Type: forms.TypeText, ID: "more", Label: text("More")}}},
		{Items: []forms.Item{
			{Type: forms.TypeSubmit, ID: "send", Label: text("Send"), VisibleIf: filled},
			{Type: forms.TypeSubmit, ID: "skip", Label: text("Skip")},
		}},
	}}
	names := func(f forms.Form) string {
		var out []string
		for _, g := range f.Groups {
			for _, it := range g.Items {
				out = append(out, string(it.Type)+":"+it.ID)
			}
			out = append(out, "|")
		}
		return strings.Join(out, " ")
	}
	if got := names(f.Visible(nil)); got != "text:why | submit:skip |" {
		t.Errorf("empty, it shows %s", got)
	}
	const all = "text:why info: | text:more | submit:send submit:skip |"
	if got := names(f.Visible([]byte(`{"why":"x"}`))); got != all {
		t.Errorf("filled, it shows %s", got)
	}
	if got := names(f); got != all {
		t.Errorf("the form itself changed: %s", got)
	}
}
