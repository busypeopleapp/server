package integration

import (
	"time"

	"busypeople.tech/server/pkg/integration/forms"
)

// MaxActions is the most actions of a message.
const MaxActions = 5

// ActionStyle is how the button of an action looks; plain when empty.
type ActionStyle string

// The styles.
const (
	// ActionPrimary is the main thing to do.
	ActionPrimary ActionStyle = "primary"
	// ActionDanger is something that cannot be undone.
	ActionDanger ActionStyle = "danger"
	// ActionInfo is something to know more.
	ActionInfo ActionStyle = "info"
)

// The types of an [ActionTarget].
const (
	TargetPage        = "page"
	TargetTask        = "task"
	TargetChat        = "chat"
	TargetEvent       = "event"
	TargetProject     = "project"
	TargetURL         = "url"
	TargetSettings    = "settings"
	TargetIntegration = "integration"
	TargetReminders   = "reminders"
	TargetCallback    = "callback"
	TargetForm        = "form"
)

// Action is a button under a message of the bot.
type Action struct {
	// Name is what the button shows per locale, keyed by locale code
	// (en_US, fr_FR), 64 characters at most each. en_US is required.
	Name map[string]string `json:"name"`
	// Style is how it looks; plain when empty.
	Style ActionStyle `json:"style,omitempty"`
	// Icon is beside the name, and only decorates it; none when nil. A server
	// or an app that does not know it shows the button without.
	Icon *Icon `json:"icon,omitempty"`
	// Target is what it does: [OpenPage], [OpenURL], [Callback]... None when
	// Disabled.
	Target ActionTarget `json:"target,omitzero"`
	// Disabled only shows the name, greyed out: to say what happened, in
	// place of a button that was used ([Client.EditMessage]). It takes only
	// a Name, a Style and an Icon.
	Disabled bool `json:"disabled,omitempty"`
	// ExpiresAt is when it stops working; never when nil.
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	// Once makes a [Callback] work for the first person who uses it only:
	// everyone then sees who did. For [OpenForm], the first who completes
	// the form. It stays used when an edit gives it again with its key.
	Once bool `json:"once,omitempty"`
	// Used is who used an action that works once; set by the server.
	Used *ActionUse `json:"used,omitempty"`
}

// ActionTarget is what an action does.
type ActionTarget struct {
	// Type is [TargetPage], [TargetURL], [TargetCallback]...
	Type string `json:"type"`
	// ID is the item to open.
	ID string `json:"id,omitempty"`
	// URL is the address to open.
	URL string `json:"url,omitempty"`
	// Key names a callback or a form.
	Key string `json:"key,omitempty"`
	// Form is the first step of a form, when the button has it.
	Form *forms.Form `json:"form,omitempty"`
}

// ActionUse is who used an action, and when.
type ActionUse struct {
	By string    `json:"by"`
	At time.Time `json:"at"`
}

// OpenPage opens a page, which the bot must be able to view (as every
// item an action opens: the server refuses the message otherwise). It
// gives no access to it: a person who may not view it is told so.
func OpenPage(id string) ActionTarget {
	return ActionTarget{Type: TargetPage, ID: id}
}

// OpenTask opens a task.
func OpenTask(id string) ActionTarget {
	return ActionTarget{Type: TargetTask, ID: id}
}

// OpenChat opens a chat, such as a channel.
func OpenChat(id string) ActionTarget {
	return ActionTarget{Type: TargetChat, ID: id}
}

// OpenEvent opens a calendar event.
func OpenEvent(id string) ActionTarget {
	return ActionTarget{Type: TargetEvent, ID: id}
}

// OpenProject opens a project.
func OpenProject(id string) ActionTarget {
	return ActionTarget{Type: TargetProject, ID: id}
}

// OpenURL opens an https address out of BusyPeople, in a new tab.
func OpenURL(u string) ActionTarget {
	return ActionTarget{Type: TargetURL, URL: u}
}

// OpenSettings opens the integration's own settings ([WithSettings]).
// Only workspace admins see the action.
func OpenSettings() ActionTarget {
	return ActionTarget{Type: TargetSettings}
}

// OpenIntegration opens the integration's page in BusyPeople. Only
// workspace admins see the action.
func OpenIntegration() ActionTarget {
	return ActionTarget{Type: TargetIntegration}
}

// OpenReminders opens the reminders of the person who uses the action.
func OpenReminders() ActionTarget {
	return ActionTarget{Type: TargetReminders}
}

// Callback tells the integration who used the action, with key (128 bytes
// at most, unique in the message): handle it with [Bot.OnMessageAction].
func Callback(key string) ActionTarget {
	return ActionTarget{Type: TargetCallback, Key: key}
}

// OpenForm opens a form in BusyPeople, with key (128 bytes at most, unique in
// the message): handle what people fill in with [Bot.OnForm]. The form opens
// at once; it is at most [forms.MaxButtonFormSize]. With nil, the bot is
// asked for it each time ([FormEvent.Opened]): when it depends on the person
// or the moment, or is bigger.
func OpenForm(key string, form *forms.Form) ActionTarget {
	return ActionTarget{Type: TargetForm, Key: key, Form: form}
}
