package integrationtest

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"time"

	"busypeople.tech/server/pkg/integration/forms"
)

// The states of a form.
const (
	FormWaiting  = "waiting"
	FormOpen     = "open"
	FormDone     = "done"
	FormCanceled = "canceled"
	FormFailed   = "failed"
)

// The errors of [Server.OpenForm] and [Server.SubmitForm].
var (
	// ErrNoFormButton is a message without such a button, or one used.
	ErrNoFormButton = errors.New("no such form button in the message")
	// ErrFormNotOpen is a form that waits for its integration, or is over.
	ErrFormNotOpen = errors.New("the form is not open")
)

// BrokenRulesError gives the rules broken by the values submitted, by input:
// the integration hears nothing.
type BrokenRulesError struct {
	Fields map[string][]forms.Rule
}

// Error implements error.
func (e *BrokenRulesError) Error() string {
	return fmt.Sprintf("the values break the rules of the form: %v", e.Fields)
}

// Form is a form a person opened, as their app gets it.
type Form struct {
	ID         string
	State      string
	Submission int
	// Form is the step to fill in, without its context.
	Form *forms.Form
	// Errors and Message are what the integration says.
	Errors  map[string]forms.Text
	Message forms.Text
	// Failure is timeout when the integration did not answer.
	Failure string
	Open    *forms.Open
}

// fakeForm is a form, with whose it is.
type fakeForm struct {
	Form

	installation, person, chat, message, key string
	// step is the current one, with its context.
	step     *forms.Form
	answered bool
}

// OpenForm opens the form of a button of a message the installation's bot
// posted, as a person clicking it. For a button without its form, it emits
// form.opened and returns the payload, to [Server.Deliver]; nil otherwise.
func (s *Server) OpenForm(installation, person, message, key string) (string, []byte, error) {
	s.mtx.Lock()
	m := s.messages[message]
	button := formButton(m, key)
	if button == nil {
		s.mtx.Unlock()
		return "", nil, ErrNoFormButton
	}
	f := &fakeForm{
		ID: NewID(), State: FormOpen, installation: installation, person: person,
		chat: fmt.Sprint(m["chat"]), message: message, key: key, step: button.Target.Form, answered: true,
	}
	asked := f.step == nil
	if asked {
		f.State, f.answered = FormWaiting, false
	}
	s.forms[f.ID] = f
	s.mtx.Unlock()
	if !asked {
		return f.ID, nil, nil
	}
	return f.ID, s.emitForm(f, "form.opened", 0, nil), nil
}

// SubmitForm submits a form, as its person pressing a button: the values are
// checked as the server does, but the items picked. It emits form.submitted
// and returns the payload, to [Server.Deliver]. The error is a
// [*BrokenRulesError] when a rule is broken.
func (s *Server) SubmitForm(form, button string, values map[string]any) ([]byte, error) {
	raw, err := json.Marshal(values)
	if err != nil {
		return nil, fmt.Errorf("failed to encode the values: %w", err)
	}
	s.mtx.Lock()
	f := s.forms[form]
	if f == nil || f.State != FormOpen || f.Submission >= forms.MaxSubmissions {
		s.mtx.Unlock()
		return nil, ErrFormNotOpen
	}
	res, err := f.step.Check(forms.Submission{Button: button, Values: raw, Now: time.Now().UTC()})
	if err == nil && len(res.Broken) > 0 {
		err = &BrokenRulesError{Fields: res.Broken}
	}
	if err != nil {
		s.mtx.Unlock()
		return nil, err
	}
	f.Submission++
	f.State, f.answered, f.Errors, f.Message, f.Failure = FormWaiting, false, nil, nil, ""
	number, about := f.Submission, f.step.Context
	s.mtx.Unlock()
	return s.emitForm(f, "form.submitted", number, map[string]any{
		"button": button, "values": res.Values, "context": about,
	}), nil
}

// CancelForm cancels a form, as its person does.
func (s *Server) CancelForm(form string) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	if f := s.forms[form]; f != nil && f.going() {
		f.State, f.step = FormCanceled, nil
	}
}

// TimeOutForm ends the wait of a form, as after 60 seconds without an answer:
// it opens again, or failed when it never had a step.
func (s *Server) TimeOutForm(form string) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	f := s.forms[form]
	if f == nil || f.State != FormWaiting {
		return
	}
	f.State, f.Failure = FormOpen, "timeout"
	if f.step == nil {
		f.State = FormFailed
	}
}

// Form is a form as its person's app gets it; empty for an unknown one.
func (s *Server) Form(form string) Form {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	f := s.forms[form]
	if f == nil {
		return Form{}
	}
	out := f.Form
	if f.step != nil {
		out.Form = new(f.step.ForApp())
	}
	return out
}

// going tells whether the form is not over.
func (f *fakeForm) going() bool {
	return f.State == FormOpen || f.State == FormWaiting
}

// emitForm emits an event of a form.
func (s *Server) emitForm(f *fakeForm, event string, submission int, more map[string]any) []byte {
	s.mtx.Lock()
	m := s.members[f.person]
	object := map[string]any{
		"form": f.ID, "submission": submission, "key": f.key, "chat": f.chat, "message": f.message,
		"locale": m[keyEffectiveLocale], "time_zone": m[keyEffectiveTimeZone],
	}
	s.mtx.Unlock()
	maps.Copy(object, more)
	return s.Emit(f.installation, event, &Actor{ID: f.person, Kind: "person"}, object)
}

// serveAnswer takes the answer of an integration to a form.
func (s *Server) serveAnswer(w http.ResponseWriter, r *http.Request) {
	a, err := forms.ParseAnswer(s.record(r, "form_answer"))
	if invalid, ok := errors.AsType[*forms.InvalidError](err); ok {
		writeError(w, http.StatusUnprocessableEntity, "InvalidRequest", invalid.Problems...)
		return
	}
	s.mtx.Lock()
	defer s.mtx.Unlock()
	if s.noIcons {
		if problems := unknownIcons("form", a.Form); len(problems) > 0 {
			writeError(w, http.StatusUnprocessableEntity, "InvalidRequest", problems...)
			return
		}
	}
	f := s.forms[r.PathValue("id")]
	switch {
	case f == nil || f.installation != caller(r).ID:
		writeError(w, http.StatusNotFound, "NotFound")
		return
	case !f.going():
		writeError(w, http.StatusConflict, "FormOver")
		return
	case f.answered || a.Submission != f.Submission:
		writeError(w, http.StatusConflict, "Conflict")
		return
	}
	f.State, f.answered, f.Failure = FormOpen, true, ""
	f.Errors, f.Message, f.Open = a.Errors, a.Message, a.Open
	switch a.Result {
	case forms.ResultForm:
		f.step = a.Form
	case forms.ResultErrors:
	case forms.ResultDone:
		f.State, f.step = FormDone, nil
		if button := formButton(s.messages[f.message], f.key); button != nil && button.Once {
			button.raw["used"] = map[string]any{"by": f.person, "at": time.Now().UTC()}
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// button is a button that opens a form.
type button struct {
	Once   bool `json:"once"`
	Used   any  `json:"used"`
	Target struct {
		Type string      `json:"type"`
		Key  string      `json:"key"`
		Form *forms.Form `json:"form"`
	} `json:"target"`

	raw map[string]any
}

// keepUsed marks as used the buttons that replace others when they work once
// and were used already, as the server does.
func keepUsed(message map[string]any, actions []any) {
	payload, _ := message["payload"].(map[string]any)
	before, _ := payload["actions"].([]any)
	id := func(one any) (map[string]any, string) {
		a, _ := one.(map[string]any)
		target, _ := a["target"].(map[string]any)
		return a, fmt.Sprint(target["type"], " ", target["key"])
	}
	used := map[string]any{}
	for _, one := range before {
		if a, key := id(one); a["used"] != nil {
			used[key] = a["used"]
		}
	}
	for _, one := range actions {
		a, key := id(one)
		if a == nil {
			continue
		}
		delete(a, "used")
		if a["once"] == true && used[key] != nil {
			a["used"] = used[key]
		}
	}
}

// formButton finds a button of a message that opens a form, not used.
func formButton(message map[string]any, key string) *button {
	payload, _ := message["payload"].(map[string]any)
	list, _ := payload["actions"].([]any)
	for _, one := range list {
		b := &button{}
		raw, err := json.Marshal(one)
		if err != nil || json.Unmarshal(raw, b) != nil {
			continue
		}
		if b.Target.Type == "form" && b.Target.Key == key && b.Used == nil {
			b.raw, _ = one.(map[string]any)
			return b
		}
	}
	return nil
}

// buttonProblems tells what is wrong with the buttons posted: their icons,
// their forms, and what the disabled ones have.
func (s *Server) buttonProblems(actions any) []string {
	raw, _ := json.Marshal(actions) //nolint:errchkjson // decoded from JSON
	var list []struct {
		Disabled  bool        `json:"disabled"`
		Once      bool        `json:"once"`
		ExpiresAt any         `json:"expires_at"`
		Icon      *forms.Icon `json:"icon"`
		Target    struct {
			Type string          `json:"type"`
			Form json.RawMessage `json:"form"`
		} `json:"target"`
	}
	_ = json.Unmarshal(raw, &list)
	var problems []string
	s.mtx.Lock()
	noIcons := s.noIcons
	s.mtx.Unlock()
	for n, a := range list {
		if a.Icon != nil && !noIcons {
			problems = append(problems, problemsAt(fmt.Sprintf("actions[%d].icon.", n), a.Icon.Validate())...)
		}
		switch {
		case a.Disabled && (a.Target.Type != "" || a.Once || a.ExpiresAt != nil):
			problems = append(problems, fmt.Sprintf("actions[%d].disabled: takes no target, expires_at nor once", n))
			continue
		case !a.Disabled && a.Target.Type == "":
			problems = append(problems,
				fmt.Sprintf("actions[%d].target: is required, unless the action is disabled", n))
			continue
		}
		if a.Target.Type != "form" || len(a.Target.Form) == 0 {
			continue
		}
		path := fmt.Sprintf("actions[%d].target.form", n)
		form, err := forms.ParseAt(path, a.Target.Form, forms.MaxButtonFormSize)
		problems = append(problems, problemsAt("", err)...)
		if noIcons {
			problems = append(problems, unknownIcons(path, form)...)
		}
	}
	return problems
}

// problemsAt are the problems of a form or an icon, their paths after prefix.
func problemsAt(prefix string, err error) []string {
	invalid, ok := errors.AsType[*forms.InvalidError](err)
	if !ok {
		return nil
	}
	out := make([]string, len(invalid.Problems))
	for n, p := range invalid.Problems {
		out[n] = prefix + p
	}
	return out
}

// unknownIcons is what a server from before the icons says of a form.
func unknownIcons(path string, form *forms.Form) []string {
	if form == nil {
		return nil
	}
	var problems []string
	for g, group := range form.Groups {
		for n, it := range group.Items {
			if it.Icon != nil {
				problems = append(problems, fmt.Sprintf("%s.groups[%d].items[%d].icon: unknown field", path, g, n))
			}
		}
	}
	return problems
}

// cleanIcon keeps the icon of an action as the server does: none when it is
// from before them, and on the left without a position. s.mtx is held.
func (s *Server) cleanIcon(action any) {
	a, _ := action.(map[string]any)
	icon, _ := a["icon"].(map[string]any)
	switch {
	case icon == nil || s.noIcons:
		delete(a, "icon")
	case icon["position"] == string(forms.IconLeft):
		delete(icon, "position")
	}
}
