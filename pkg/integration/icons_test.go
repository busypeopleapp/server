package integration_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/forms"
	"busypeople.tech/server/pkg/integration/integrationtest"
)

// iconForm is askForm with an icon on its button.
func iconForm() *forms.Form {
	f := askForm()
	items := f.Groups[0].Items
	items[len(items)-1].Icon = &integration.Icon{Name: "bot", Position: integration.IconRight}
	return f
}

// submitIcon is the icon of the button of a form.
func submitIcon(f *forms.Form) *integration.Icon {
	if f == nil {
		return nil
	}
	items := f.Groups[0].Items
	return items[len(items)-1].Icon
}

func iconClient(t *testing.T) (*integrationtest.Server, *integration.Client) {
	t.Helper()
	fake := integrationtest.NewServer()
	t.Cleanup(fake.Close)
	in := fake.AddInstallation("Bot", []string{"chats:write"}, []string{"message.action", "form.submitted"})
	return fake, integration.NewClient(exchange(t, fake, in.ID), integration.WithHTTPClient(fake.Client()))
}

func TestActionIcons(t *testing.T) {
	_, c := iconClient(t)
	name := map[string]string{"en_US": "Ask"}
	actions := []integration.Action{
		{Name: name, Target: integration.Callback("none")},
		{Name: name, Target: integration.Callback("left"), Icon: &integration.Icon{Name: "bot"}},
		{
			Name:   name,
			Target: integration.Callback("said"),
			Icon:   &integration.Icon{Name: "bot", Position: integration.IconLeft},
		},
		{Name: name, Disabled: true, Icon: &integration.Icon{Name: "check", Position: integration.IconRight}},
		{Name: name, Target: integration.OpenForm("ask", iconForm())},
	}
	want := []*integration.Icon{
		nil,
		{Name: "bot"},
		{Name: "bot"},
		{Name: "check", Position: integration.IconRight},
		nil,
	}
	check := func(msg *integration.Message, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		got := msg.Actions()
		for n := range want {
			if !reflect.DeepEqual(got[n].Icon, want[n]) {
				t.Errorf("the button %d has the icon %+v, want %+v", n, got[n].Icon, want[n])
			}
		}
		if icon := submitIcon(got[4].Target.Form); icon == nil || icon.Name != "bot" {
			t.Errorf("the button of the form has the icon %+v", icon)
		}
	}
	chat := integrationtest.NewID()
	msg, err := c.PostMessage(t.Context(), chat, integration.NewMessage{Body: "Hi", Actions: actions})
	check(msg, err)
	check(c.EditMessage(t.Context(), chat, msg.ID, integration.MessageEdit{Body: "Hello"}))
	check(c.EditMessage(t.Context(), chat, msg.ID, integration.MessageEdit{Actions: actions}))
}

func TestActionIcons_wrong(t *testing.T) {
	fake, c := iconClient(t)
	wrong := iconForm()
	submitIcon(wrong).Name = "Not A Name"
	button := func(icon integration.Icon) integration.Action {
		return integration.Action{
			Name: map[string]string{"en_US": "Ask"}, Target: integration.Callback("ask"), Icon: &icon,
		}
	}
	for want, action := range map[string]integration.Action{
		"actions[0].icon.name":                                button(integration.Icon{Name: "<svg>"}),
		"actions[0].icon.position":                            button(integration.Icon{Name: "bot", Position: "top"}),
		"actions[0].target.form.groups[0].items[4].icon.name": askButton(wrong),
	} {
		sent := len(fake.Posted())
		_, err := c.PostMessage(t.Context(), integrationtest.NewID(), integration.NewMessage{
			Body: "Hi", Actions: []integration.Action{action},
		})
		apiErr, ok := errors.AsType[*integration.APIError](err)
		if !ok || len(apiErr.Details) != 1 || !strings.HasPrefix(apiErr.Details[0], want) {
			t.Errorf("answered %v, want %s", err, want)
		}
		if len(fake.Posted()) != sent+1 {
			t.Errorf("a wrong icon was sent again")
		}
	}
}

// On a server from before the icons, nothing fails because of one.
func TestIcons_olderServer(t *testing.T) {
	fake, c := iconClient(t)
	fake.SetNoIcons(true)
	chat := integrationtest.NewID()
	plain := integration.Action{
		Name: map[string]string{"en_US": "Done"}, Target: integration.Callback("done"),
		Icon: &integration.Icon{Name: "check"},
	}
	// sent is how many calls were made since the last time.
	before := 0
	sent := func() int {
		n := len(fake.Posted()) - before
		before += n
		return n
	}

	// Without a form, once is enough.
	msg, err := c.PostMessage(t.Context(), chat, integration.NewMessage{
		Body: "Hi", Actions: []integration.Action{plain},
	})
	if err != nil || len(msg.Actions()) != 1 || msg.Actions()[0].Icon != nil || sent() != 1 {
		t.Fatalf("PostMessage answered %+v, %v", msg, err)
	}

	form := iconForm()
	actions := []integration.Action{plain, askButton(form)}
	given := slices.Clone(actions)
	id := integrationtest.NewID()
	msg, err = c.PostMessage(t.Context(), chat, integration.NewMessage{ID: id, Body: "Hi", Actions: actions})
	if err != nil || msg.ID != id || len(msg.Actions()) != 2 || submitIcon(msg.Actions()[1].Target.Form) != nil ||
		sent() != 2 {
		t.Fatalf("PostMessage answered %+v, %v", msg, err)
	}
	msg, err = c.EditMessage(t.Context(), chat, id, integration.MessageEdit{Body: "Hello", Actions: actions})
	if err != nil || msg.Body != "Hello" || len(msg.Actions()) != 2 || sent() != 2 {
		t.Fatalf("EditMessage answered %+v, %v", msg, err)
	}
	if !reflect.DeepEqual(actions, given) || submitIcon(form) == nil {
		t.Errorf("what the bot gave changed: %+v", actions)
	}

	// What else is wrong is still told.
	wrong := iconForm()
	wrong.Title = nil
	_, err = c.PostMessage(t.Context(), chat, integration.NewMessage{
		Body: "Hi", Actions: []integration.Action{askButton(wrong)},
	})
	apiErr, ok := errors.AsType[*integration.APIError](err)
	if !ok || len(apiErr.Details) != 1 || !strings.HasPrefix(apiErr.Details[0], "actions[0].target.form.title") {
		t.Errorf("a wrong form answered %v", err)
	}
}

func TestFormIcons(t *testing.T) {
	for name, older := range map[string]bool{"a server with icons": false, "an older server": true} {
		t.Run(name, func(t *testing.T) {
			next := iconForm()
			b := newFormBot(t, askButton(nil), func(ctx context.Context, e *integration.FormEvent) error {
				return e.Next(ctx, next)
			})
			b.fake.SetNoIcons(older)
			id, payload, err := b.fake.OpenForm(b.in, b.alice, b.message, "ask")
			if err != nil {
				t.Fatal(err)
			}
			b.deliver(t, payload)
			got := b.fake.Form(id)
			if got.State != integrationtest.FormOpen || got.Form == nil {
				t.Fatalf("the form is %+v", got)
			}
			if icon := submitIcon(got.Form); (icon == nil) != older {
				t.Errorf("its button has the icon %+v", icon)
			}
			if submitIcon(next) == nil {
				t.Error("what the bot gave changed")
			}
		})
	}
}
