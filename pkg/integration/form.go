package integration

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"busypeople.tech/server/pkg/integration/forms"
)

// FormEvent is form.opened or form.submitted: someone opened a form of the
// bot whose button came without it ([OpenForm] with nil), or submitted one.
// [Event.Actor] is who did. Answer it once, within 60 seconds, with
// [FormEvent.Next], [FormEvent.Errors] or [FormEvent.Done].
type FormEvent struct {
	*Event

	// Form is the form's id, and Submission its number: 0 when it was
	// opened, then 1, 2, 3...
	Form       string
	Submission int
	// Key is the button's, in Message of Chat.
	Key     string
	Chat    string
	Message string
	// Locale (fr_FR) and TimeZone (Europe/Paris) are the person's.
	Locale   string
	TimeZone string
	// Button is the id of the submit pressed; empty when opened.
	Button string
	// Values are what the person filled in, by input id, once it follows the
	// form's rules: never trust them further, and never log them.
	Values FormValues
	// Context is the [forms.Form.Context] of the form submitted.
	Context string
	// App is the AI app that submitted for the person; nil without one.
	App *FormApp
}

// FormApp is an AI app that acts for a person.
type FormApp struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// FormValues are the values of a form, by input id, without the empty and
// hidden ones.
type FormValues map[string]any

// String is the value of a text, date, time or select, or the id of an item
// picked; empty without one.
func (v FormValues) String(id string) string {
	s, _ := v[id].(string)
	return s
}

// Strings are the ids chosen in an input with Multiple.
func (v FormValues) Strings(id string) []string {
	switch list := v[id].(type) {
	case []string:
		return list
	case []any:
		out := make([]string, 0, len(list))
		for _, one := range list {
			if s, ok := one.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// Number is the value of a number, and whether there is one.
func (v FormValues) Number(id string) (float64, bool) {
	n, ok := v[id].(float64)
	return n, ok
}

// Bool is the value of a checkbox or a switch.
func (v FormValues) Bool(id string) bool {
	b, _ := v[id].(bool)
	return b
}

// OnForm adds a handler of the forms opened by the buttons named key
// ([OpenForm]), at each step. It adds form.opened and form.submitted to the
// manifest, and needs chats:read, and chats:write to answer.
//
// It runs once per submission: the same event coming again while it runs
// waits for it. Past 10 seconds the server sends a webhook again, and over
// the WebSocket the next events wait: give long work to a goroutine, that
// answers within the 60 seconds.
func (b *Bot) OnForm(key string, fn func(ctx context.Context, e *FormEvent) error) {
	handler := func(ctx context.Context, e *Event) error {
		f, err := decodeFormEvent(e)
		if err != nil || f.Key != key {
			return err
		}
		return b.onceForForm(ctx, e.Integration+"/"+key+"/"+f.Form+"/"+strconv.Itoa(f.Submission),
			func() error { return fn(ctx, f) })
	}
	b.On(EventFormOpened, handler)
	b.On(EventFormSubmitted, handler)
}

// Opened tells whether the form was just opened, and waits for its first
// step.
func (e *FormEvent) Opened() bool {
	return e.Submission == 0
}

// Next answers with the first form, or the next step.
func (e *FormEvent) Next(ctx context.Context, form *forms.Form) error {
	return e.answer(ctx, forms.Answer{Result: forms.ResultForm, Form: form})
}

// Errors answers that something must be corrected: by input id, with a text
// for the whole, or both. The person gets the same form, with what they
// typed.
func (e *FormEvent) Errors(ctx context.Context, inputs map[string]forms.Text, message forms.Text) error {
	return e.answer(ctx, forms.Answer{Result: forms.ResultErrors, Errors: inputs, Message: message})
}

// Done ends the form, with a text to show unless it is nil. It then opens an
// item the bot sees, or an address, when given: [OpenPage], [OpenTask],
// [OpenChat], [OpenEvent], [OpenProject] or [OpenURL]; only the first counts.
func (e *FormEvent) Done(ctx context.Context, message forms.Text, open ...ActionTarget) error {
	a := forms.Answer{Result: forms.ResultDone, Message: message}
	if len(open) > 0 {
		a.Open = &forms.Open{Type: forms.OpenType(open[0].Type), ID: open[0].ID, URL: open[0].URL}
	}
	return e.answer(ctx, a)
}

// AnswerForm answers a form opened or submitted (chats:write), for an
// integration that answers later than its handler; [FormEvent] does it
// otherwise. It is not counted in the calls per minute.
//
// The error matches [ErrFormAnswered] when the answer comes too late, and
// [*forms.InvalidError] when the form is wrong, before anything is sent.
func (c *Client) AnswerForm(ctx context.Context, form string, a forms.Answer) error {
	if a.Form != nil {
		if err := a.Form.Validate(); err != nil {
			return fmt.Errorf("failed to answer a form: %w", err)
		}
	}
	err := c.doWithIcons(ctx, http.MethodPut, "/forms/"+url.PathEscape(form), a, func() any {
		if a.Form != nil {
			a.Form = new(a.Form.WithoutIcons())
		}
		return a
	}, nil)
	if apiErr, ok := errors.AsType[*APIError](err); ok && apiErr.Status == http.StatusConflict {
		return fmt.Errorf("%w: %w", ErrFormAnswered, err)
	}
	return err
}

func (e *FormEvent) answer(ctx context.Context, a forms.Answer) error {
	a.Submission = e.Submission
	return e.Client().AnswerForm(ctx, e.Form, a)
}

// formRun is the handling of a submission, going on.
type formRun struct {
	done chan struct{}
	err  error
}

// onceForForm runs fn, unless it runs already for the same submission: it
// then waits for its result.
func (b *Bot) onceForForm(ctx context.Context, id string, fn func() error) error {
	b.mtx.Lock()
	if run := b.formRuns[id]; run != nil {
		b.mtx.Unlock()
		select {
		case <-run.done:
			return run.err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	// A handler that panics leaves the others an error, to get it again.
	run := &formRun{done: make(chan struct{}), err: ErrRetry}
	b.formRuns[id] = run
	b.mtx.Unlock()
	defer func() {
		b.mtx.Lock()
		delete(b.formRuns, id)
		b.mtx.Unlock()
		close(run.done)
	}()
	run.err = fn()
	return run.err
}

// decodeFormEvent reads a form event.
func decodeFormEvent(e *Event) (*FormEvent, error) {
	var o struct {
		Form       string     `json:"form"`
		Submission int        `json:"submission"`
		Key        string     `json:"key"`
		Chat       string     `json:"chat"`
		Message    string     `json:"message"`
		Locale     string     `json:"locale"`
		TimeZone   string     `json:"time_zone"`
		Button     string     `json:"button"`
		Values     FormValues `json:"values"`
		Context    string     `json:"context"`
		App        *FormApp   `json:"via_app"`
	}
	err := e.Decode(&o)
	return &FormEvent{
		Event: e, Form: o.Form, Submission: o.Submission, Key: o.Key, Chat: o.Chat, Message: o.Message,
		Locale: o.Locale, TimeZone: o.TimeZone, Button: o.Button, Values: o.Values, Context: o.Context, App: o.App,
	}, err
}
