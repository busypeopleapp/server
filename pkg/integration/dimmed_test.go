package integration_test

import (
	"testing"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/integrationtest"
)

func TestDimmed(t *testing.T) {
	_, c := iconClient(t)
	chat := integrationtest.NewID()
	actions := []integration.Action{{Name: map[string]string{"en_US": "Done"}, Target: integration.Callback("done")}}
	msg, err := c.PostMessage(t.Context(), chat, integration.NewMessage{Body: "Request", Actions: actions})
	if err != nil {
		t.Fatal(err)
	}
	if msg.Dimmed() {
		t.Error("dimmed from the start")
	}
	for _, step := range []struct {
		name    string
		edit    integration.MessageEdit
		body    string
		dimmed  bool
		buttons int
	}{
		{"dimmed alone", integration.MessageEdit{Dimmed: new(true)}, "Request", true, 1},
		{"the text only", integration.MessageEdit{Body: "Handled"}, "Handled", true, 1},
		{"its buttons removed", integration.MessageEdit{Actions: []integration.Action{}}, "Handled", true, 0},
		{"its buttons back", integration.MessageEdit{Actions: actions}, "Handled", true, 1},
		{"as usual again", integration.MessageEdit{Dimmed: new(false)}, "Handled", false, 1},
	} {
		got, errEdit := c.EditMessage(t.Context(), chat, msg.ID, step.edit)
		if errEdit != nil {
			t.Fatalf("%s: %v", step.name, errEdit)
		}
		if got.Body != step.body || got.Dimmed() != step.dimmed || len(got.Actions()) != step.buttons {
			t.Errorf("%s: got %q, dimmed %t, %d buttons", step.name, got.Body, got.Dimmed(), len(got.Actions()))
		}
	}
	msg, err = c.PostMessage(t.Context(), chat, integration.NewMessage{Body: "For your information", Dimmed: true})
	if err != nil || !msg.Dimmed() {
		t.Errorf("posted dimmed: got %+v, %v", msg, err)
	}
}
