package forms_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"busypeople.tech/server/pkg/integration/forms"
)

func TestIcon_Validate(t *testing.T) {
	for _, icon := range []forms.Icon{
		{Name: "bot"}, {Name: "bot", Position: forms.IconLeft}, {Name: "arrow-down-0-1", Position: forms.IconRight},
		{Name: strings.Repeat("a", 64)},
	} {
		if err := icon.Validate(); err != nil {
			t.Errorf("%+v is refused: %v", icon, err)
		}
	}
	for _, tc := range []struct {
		icon forms.Icon
		want string
	}{
		{forms.Icon{Position: forms.IconRight}, "name: "},
		{forms.Icon{Name: strings.Repeat("a", 65)}, "name: "},
		{forms.Icon{Name: "Bot"}, "name: "},
		{forms.Icon{Name: "bot", Position: "top"}, "position: "},
	} {
		icon, want := tc.icon, tc.want
		invalid, ok := errors.AsType[*forms.InvalidError](icon.Validate())
		if !ok || len(invalid.Problems) != 1 || !strings.HasPrefix(invalid.Problems[0], want) {
			t.Errorf("%+v answered %v, want %q", icon, invalid, want)
		}
	}
}

// An icon on the left is the same whether it says so or not, and a form
// written again is not longer.
func TestIcon_left(t *testing.T) {
	raw := []byte(`{"version":1,"title":{"en_US":"Form"},"groups":[{"items":[` +
		`{"type":"submit","id":"ok","label":{"en_US":"OK"},"icon":{"name":"bot"}},` +
		`{"type":"cancel","icon":{"name":"x","position":"left"}}]}]}`)
	f, err := forms.Parse(raw, forms.MaxFormSize)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range f.Groups[0].Items {
		if it.Icon == nil || it.Icon.Position != "" {
			t.Errorf("read the icon %+v", it.Icon)
		}
	}
	if again, _ := json.Marshal(f); len(again) > len(raw) {
		t.Errorf("written again as %s", again)
	}
}

func TestForm_WithoutIcons(t *testing.T) {
	f := forms.Form{Title: forms.Text{"en_US": "Form"}, Groups: []forms.Group{{Items: []forms.Item{
		{Type: forms.TypeSubmit, ID: "ok", Label: forms.Text{"en_US": "OK"}, Icon: &forms.Icon{Name: "bot"}},
		{Type: forms.TypeCancel, Icon: &forms.Icon{Name: "x"}},
	}}}}
	for _, it := range f.WithoutIcons().Groups[0].Items {
		if it.Icon != nil {
			t.Errorf("the %s has the icon %+v", it.Type, it.Icon)
		}
	}
	for _, it := range f.Groups[0].Items {
		if it.Icon == nil {
			t.Errorf("the form itself lost the icon of its %s", it.Type)
		}
	}
}
