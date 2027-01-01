package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/pkg/integration/forms"
	"busypeople.tech/server/pkg/types"
)

// FormAnswerWait is how long open_form and submit_form wait for the
// integration's answer.
const FormAnswerWait = 20 * time.Second

// The states of a [Button].
const (
	ButtonUsable   = "usable"
	ButtonExpired  = "expired"
	ButtonUsed     = "used"
	ButtonDisabled = "disabled"
)

// Button is a button under a message of an integration's bot.
type Button struct {
	Name      string     `json:"name"`
	Does      string     `json:"does,omitempty"       jsonschema:"form: opens a form, which open_form does; callback: tells the bot, which only a person can do, in BusyPeople; url, page, task, chat, event, project, reminders, settings or integration: opens that"`
	Key       string     `json:"key,omitempty"        jsonschema:"names a form button, for open_form, or a callback"`
	ID        string     `json:"id,omitempty"         jsonschema:"the id of the item it opens"`
	Number    int64      `json:"number,omitempty"     jsonschema:"the number of the task it opens"`
	URL       string     `json:"url,omitempty"`
	State     string     `json:"state"                jsonschema:"usable, expired, used (it works once) or disabled (it only shows its name)"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	UsedBy    *UserRef   `json:"used_by,omitempty"`
}

// OpenFormInput designates a button that opens a form.
type OpenFormInput struct {
	Channel string `json:"channel" jsonschema:"the conversation id"`
	Message string `json:"message" jsonschema:"the id of the message with the button"`
	Key     string `json:"key"     jsonschema:"the key of the button, from read_messages"`
}

// SubmitFormInput is a form filled in.
type SubmitFormInput struct {
	Form       string         `json:"form"             jsonschema:"the form's id"`
	Submission int32          `json:"submission"       jsonschema:"the form's submission number as last read, plus one: 1 the first time"`
	Button     string         `json:"button"           jsonschema:"the id of the submit item pressed"`
	Values     map[string]any `json:"values,omitempty" jsonschema:"the values, by input id"`
}

// GetFormInput designates a form.
type GetFormInput struct {
	Form string `json:"form" jsonschema:"the form's id"`
}

// Form is a form the user has open, its texts in their language.
type Form struct {
	ID          string `json:"id"`
	State       string `json:"state"                 jsonschema:"open: to fill in; waiting: the integration has not answered yet; done, canceled or failed: over"`
	Next        string `json:"next,omitempty"        jsonschema:"what to do now"`
	Submission  int32  `json:"submission"            jsonschema:"how many times it was submitted: submit_form takes this plus one"`
	Integration string `json:"integration,omitempty" jsonschema:"the integration that asks"`
	// Step is a [forms.Form]: any keeps its schema, a large one, out of the
	// tool list.
	Step      any               `json:"form,omitempty"      jsonschema:"what to fill in: title, description, and groups of items (see open_form)"`
	Values    map[string]any    `json:"values,omitempty"    jsonschema:"the values last submitted, when the same step is to correct"`
	Errors    map[string]string `json:"errors,omitempty"    jsonschema:"what the integration refused, by input id"`
	Message   string            `json:"message,omitempty"   jsonschema:"what the integration says"`
	Failure   string            `json:"failure,omitempty"   jsonschema:"timeout: the integration did not answer in time"`
	Opens     *FormOpens        `json:"opens,omitempty"     jsonschema:"what the integration gives at the end"`
	TimeZone  string            `json:"time_zone,omitempty" jsonschema:"the time zone that today and now follow in the form"`
	ExpiresAt time.Time         `json:"expires_at"          jsonschema:"when it is deleted if nothing changes"`
}

// FormOpens is what the end of a form opens.
type FormOpens struct {
	Type   string `json:"type"             jsonschema:"page, task, chat, event, project or url"`
	ID     string `json:"id,omitempty"`
	Number int64  `json:"number,omitempty" jsonschema:"the number of the task"`
	URL    string `json:"url,omitempty"`
}

// formGuide explains the forms to the AI apps.
const formGuide = "\n\nA form is groups of items. Inputs have an id, a label, and maybe required, rules, options " +
	"or a starting value: text, multiline, email, url, phone (+33612345678) and time (09:30) take a string; date a " +
	"string like 2027-01-04, datetime one like 2027-01-04T09:30:00+01:00; number a number; checkbox and switch a " +
	"boolean; select the id of an option; member, chat, project, label and page the id of an item that both the user " +
	"and the bot see. With multiple, a list of ids. An item or group with visible_if only counts when its condition " +
	"holds: leave out the values of hidden inputs. The submit items are the buttons to press: one with people_only " +
	"is for a person, who presses it in BusyPeople, and is refused here. Ask the user for what you don't know, " +
	"and before a button with confirm, rather than guess."

// registerFormTools adds the tools on the forms of bots' buttons.
func (h *Handler) registerFormTools(full, read *sdk.Server) {
	addTool(h, full, read, toolSpec{
		name:  "open_form",
		title: "Open a form",
		description: "Opens the form of a button of an integration's message (read_messages gives the buttons), as " +
			"the user, or gives back the one they have open. Fill it in with submit_form: nothing is sent before." +
			formGuide,
		write: true,
	}, h.openForm)
	addTool(h, full, read, toolSpec{
		name:  "submit_form",
		title: "Submit a form",
		description: "Submits a form as the user, by pressing one of its buttons, then waits up to 20 seconds for the " +
			"integration's answer: another step to fill in, errors to correct, or the end. Values that break the " +
			"rules are refused, with the rules broken by each input, and nothing is sent. When the answer is " +
			"still waiting, call get_form a few seconds later; do not submit again.",
		write: true,
		// What the integration does with it is out of BusyPeople.
		openWorld: true,
	}, h.submitForm)
	addTool(h, full, read, toolSpec{
		name:  "get_form",
		title: "Get a form",
		description: "Reads a form the user has open: its state, the step to fill in and the integration's answer. " +
			"Kept for an hour after its last change.",
	}, h.getForm)
}

func (h *Handler) openForm(ctx context.Context, c *Caller, in OpenFormInput) (Form, *oauth.Target, error) {
	ch, err := h.readableChat(ctx, c, in.Channel)
	if err != nil {
		return Form{}, nil, err
	}
	message, err := parseID("message", in.Message)
	if err != nil {
		return Form{}, nil, err
	}
	f, _, err := h.chats.OpenForm(ctx, c.Workspace.ID(), ch.ID, message, in.Key, chatActor(c))
	if err != nil {
		return Form{}, nil, formError(err)
	}
	f = h.awaitForm(ctx, c, f)
	return formOut(c, f), &oauth.Target{Type: "message", ID: message.String(), Label: ch.Name}, nil
}

func (h *Handler) submitForm(ctx context.Context, c *Caller, in SubmitFormInput) (Form, *oauth.Target, error) {
	id, err := h.formID(ctx, c, in.Form)
	if err != nil {
		return Form{}, nil, err
	}
	if in.Values == nil {
		in.Values = map[string]any{}
	}
	values, err := json.Marshal(in.Values)
	if err != nil {
		return Form{}, nil, fmt.Errorf("failed to encode the values of a form: %w", err)
	}
	f, err := h.chats.SubmitForm(ctx, c.Workspace.ID(), id, chats.FormSubmission{
		Number: in.Submission, Button: in.Button, Values: values,
	}, chatActor(c))
	if err != nil {
		return Form{}, nil, formError(err)
	}
	f = h.awaitForm(ctx, c, f)
	return formOut(c, f), formTarget(f), nil
}

func (h *Handler) getForm(ctx context.Context, c *Caller, in GetFormInput) (Form, *oauth.Target, error) {
	id, err := h.formID(ctx, c, in.Form)
	if err != nil {
		return Form{}, nil, err
	}
	f, err := h.chats.Form(ctx, c.Workspace.ID(), id, chatActor(c))
	if err != nil {
		return Form{}, nil, formError(err)
	}
	return formOut(c, f), formTarget(f), nil
}

// formID reads the id of a form, where conversations are on.
func (h *Handler) formID(ctx context.Context, c *Caller, raw string) (types.IDV7, error) {
	id, err := parseID("form", raw)
	if err != nil {
		return types.IDV7{}, err
	}
	if err = h.chats.RequireEnabled(ctx, c.Workspace.ID()); err != nil {
		return types.IDV7{}, chatError(err)
	}
	return id, nil
}

// awaitForm waits for the integration's answer to a form, up to
// [FormAnswerWait]. It never fails: what was sent is sent, so the app must
// get the form as last read, not an error that makes it send again.
func (h *Handler) awaitForm(ctx context.Context, c *Caller, f chats.BotForm) chats.BotForm {
	ctx, cancel := context.WithTimeout(ctx, FormAnswerWait)
	defer cancel()
	// Most integrations answer at once; the others take seconds.
	const first, longest = 250 * time.Millisecond, time.Second
	for pause := first; f.State == repository.ChatFormStateWaiting; pause = min(2*pause, longest) {
		select {
		case <-ctx.Done():
			return f
		case <-time.After(pause):
		}
		next, err := h.chats.Form(ctx, c.Workspace.ID(), f.ID, chatActor(c))
		if err != nil {
			if ctx.Err() == nil {
				h.logger.Warn("failed to read a form waiting for its answer", zap.Error(err))
			}
			return f
		}
		f = next
	}
	return f
}

// formTarget is a form, for the call history.
func formTarget(f chats.BotForm) *oauth.Target {
	return &oauth.Target{Type: "form", ID: f.ID.String(), Label: f.Name}
}

// formOut writes a form, its texts in the caller's language.
func formOut(c *Caller, f chats.BotForm) Form {
	locale := c.User.Locale().Code()
	out := Form{
		ID:          f.ID.String(),
		State:       string(f.State),
		Next:        formNext(f),
		Submission:  f.Submission,
		Integration: f.Name,
		Message:     integrations.LocalizedText(f.Message).Resolve(locale),
		Failure:     f.Failure,
		TimeZone:    f.TimeZone,
		ExpiresAt:   f.ExpiresAt,
	}
	if f.Form != nil {
		out.Step = formIn(*f.Form, locale)
	}
	if len(f.Values) > 0 {
		// Stored by the server, always an object.
		_ = json.Unmarshal(f.Values, &out.Values)
	}
	if len(f.Errors) > 0 {
		out.Errors = make(map[string]string, len(f.Errors))
		for input, text := range f.Errors {
			out.Errors[input] = integrations.LocalizedText(text).Resolve(locale)
		}
	}
	if f.Open != nil {
		out.Opens = &FormOpens{
			Type: string(f.Open.Type), ID: ptrID(f.Open.ID), Number: f.Open.Number, URL: f.Open.URL,
		}
	}
	return out
}

// formNext tells the app what to do with a form.
func formNext(f chats.BotForm) string {
	switch f.State {
	case repository.ChatFormStateWaiting:
		return "The integration has not answered yet: call get_form in a few seconds. Do not submit again."
	case repository.ChatFormStateOpen:
		switch {
		case f.Failure != "":
			return "The integration did not answer in time. It may have done the work: check with the user before " +
				"submitting again."
		case len(f.Errors) > 0 || len(f.Message) > 0 && len(f.Values) > 0:
			return "Correct what the integration refused, then call submit_form."
		default:
			return "Fill in the form, then call submit_form."
		}
	case repository.ChatFormStateFailed:
		return "The integration did not give its form: try open_form again later."
	case repository.ChatFormStateDone, repository.ChatFormStateCanceled:
		return ""
	default:
		return ""
	}
}

// formIn keeps the texts of a form in a language only, else in en_US: an app
// reads one, and a form may have many.
func formIn(f forms.Form, locale repository.Locale) forms.Form {
	in := func(t forms.Text) forms.Text {
		if len(t) == 0 {
			return nil
		}
		s, shown := integrations.LocalizedText(t).Shown(locale)
		return forms.Text{string(shown): s}
	}
	f.Title, f.Description = in(f.Title), in(f.Description)
	f.Groups = slices.Clone(f.Groups)
	for g := range f.Groups {
		group := &f.Groups[g]
		group.Title, group.Description = in(group.Title), in(group.Description)
		group.Items = slices.Clone(group.Items)
		for n := range group.Items {
			it := &group.Items[n]
			it.Icon = nil // the label says it all
			for _, t := range []*forms.Text{
				&it.Label, &it.Placeholder, &it.Help, &it.Text, &it.Waiting, &it.Confirm,
			} {
				*t = in(*t)
			}
			it.Messages = maps.Clone(it.Messages)
			for rule, t := range it.Messages {
				it.Messages[rule] = in(t)
			}
			it.Options = slices.Clone(it.Options)
			for o := range it.Options {
				it.Options[o].Label, it.Options[o].Description = in(it.Options[o].Label), in(it.Options[o].Description)
			}
		}
	}
	return f
}

// payloadOut writes the buttons of a message, but those only workspace admins
// are shown, and whether it is dimmed.
func payloadOut(ctx context.Context, m chats.Message, people *people) ([]Button, bool) {
	if len(m.Payload) == 0 {
		return nil, false
	}
	var payload struct {
		Actions []chats.Action `json:"actions"`
		Dimmed  bool           `json:"dimmed"`
	}
	if err := json.Unmarshal(m.Payload, &payload); err != nil {
		people.h.logger.Warn("failed to read what a message carries", zap.Error(err))
		return nil, false
	}
	locale := people.c.User.Locale().Code()
	var out []Button
	for _, a := range payload.Actions {
		if (a.Target.Type == chats.ActionSettings || a.Target.Type == chats.ActionIntegration) && !people.c.Admin {
			continue
		}
		b := Button{
			Name:      a.Name.Resolve(locale),
			Does:      string(a.Target.Type),
			Key:       a.Target.Key,
			ID:        ptrID(a.Target.ID),
			Number:    a.Target.Number,
			URL:       a.Target.URL,
			State:     ButtonUsable,
			ExpiresAt: a.ExpiresAt,
		}
		switch {
		case a.Disabled:
			b.State = ButtonDisabled
		case a.Used != nil:
			b.State, b.UsedBy = ButtonUsed, new(people.ref(ctx, a.Used.By))
		case a.ExpiresAt != nil && !a.ExpiresAt.After(time.Now()):
			b.State = ButtonExpired
		}
		out = append(out, b)
	}
	return out, payload.Dimmed
}

// formError tells the app why a call on a form failed.
func formError(err error) error {
	if broken, ok := errors.AsType[*chats.BrokenRulesError](err); ok {
		return brokenRules(broken.Fields)
	}
	switch {
	case errors.Is(err, chats.ErrPeopleOnly):
		return Denied("this button is for people: ask the user to open the form in BusyPeople, from the message's " +
			"button, and to press it themselves. Nothing was sent")
	case errors.Is(err, chats.ErrNoSuchForm):
		return Invalid("no such form: it was deleted, or is not the user's. open_form opens another")
	case errors.Is(err, chats.ErrFormOver):
		return Invalid("this form is over: open_form opens another")
	case errors.Is(err, chats.ErrFormWaiting):
		return Invalid("the integration has not answered the last submission yet: call get_form in a few seconds")
	case errors.Is(err, chats.ErrFormSubmission):
		return Invalid("submission is not the next number: the form changed. Read it with get_form, then give its " +
			"submission plus one")
	case errors.Is(err, chats.ErrFormValues):
		return Invalid("values is not an object of values by input id, or is too big")
	case errors.Is(err, chats.ErrNoSuchFormButton):
		return Invalid("the form shows no such button: button is the id of an item of type submit")
	case errors.Is(err, chats.ErrNoSuchMessage), errors.Is(err, chats.ErrMessageDeleted):
		return Invalid("no such message in this conversation")
	case errors.Is(err, chats.ErrNoSuchAction):
		return Invalid("the message has no such button opening a form: read_messages gives the keys")
	case errors.Is(err, chats.ErrActionOver):
		return Denied("the button expired, was used or is gone")
	case errors.Is(err, chats.ErrActionUnheard):
		return Denied(
			"the integration does not answer now: it is off, not set up, or its bot is no longer in the conversation",
		)
	case errors.Is(err, chats.ErrForbidden):
		return Denied("the user is no longer in the conversation of this form")
	default:
		return chatError(err)
	}
}

// brokenRules tells the rules broken by each input, never the values.
func brokenRules(fields map[string][]forms.Rule) error {
	lines := make([]string, 0, len(fields))
	for _, input := range slices.Sorted(maps.Keys(fields)) {
		rules := make([]string, len(fields[input]))
		for n, rule := range fields[input] {
			rules[n] = ruleText(rule)
		}
		lines = append(lines, "- "+input+": "+strings.Join(rules, "; "))
	}
	return Invalid("nothing was sent, these inputs are to correct:\n%s", strings.Join(lines, "\n"))
}

// ruleText names a rule, explained when the form does not tell it.
func ruleText(r forms.Rule) string {
	switch r { //nolint:exhaustive // the others are in the form
	case forms.RuleRequired:
		return "required"
	case forms.RuleFormat:
		return "format, not a value of its type"
	case forms.RuleNotFound:
		return "not_found, the user sees no such item"
	case forms.RuleBotAccess:
		return "bot_access, the integration's bot does not see this item"
	case forms.RuleUnknown:
		return "unknown, the form has no such input"
	default:
		return string(r)
	}
}
