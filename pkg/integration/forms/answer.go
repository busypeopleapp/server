package forms

import (
	"maps"
	"net/url"
	"slices"
)

// AnswerResult is what an integration answers.
type AnswerResult string

// The answers.
const (
	// ResultForm gives the first form, or the next step.
	ResultForm AnswerResult = "form"
	// ResultErrors keeps the form, with what to correct.
	ResultErrors AnswerResult = "errors"
	// ResultDone ends the form.
	ResultDone AnswerResult = "done"
)

// OpenType is what the end of a form opens.
type OpenType string

// What the end of a form opens: an item the bot sees, or an address.
const (
	OpenPage    OpenType = "page"
	OpenTask    OpenType = "task"
	OpenChat    OpenType = "chat"
	OpenEvent   OpenType = "event"
	OpenProject OpenType = "project"
	OpenURL     OpenType = "url"
)

// Answer is what an integration answers to a form opened or submitted.
type Answer struct {
	// Submission is the number of the event it answers: 0 for a form opened.
	Submission int          `json:"submission"`
	Result     AnswerResult `json:"result"`
	// Form is the one of [ResultForm].
	Form *Form `json:"form,omitempty"`
	// Errors are, for [ResultErrors], what is wrong by input id.
	Errors map[string]Text `json:"errors,omitempty"`
	// Message is shown with [ResultErrors] and [ResultDone].
	Message Text `json:"message,omitempty"`
	// Open is what [ResultDone] opens.
	Open *Open `json:"open,omitempty"`
}

// Open is an item, by its ID, or a URL.
type Open struct {
	Type OpenType `json:"type"`
	ID   string   `json:"id,omitempty"`
	URL  string   `json:"url,omitempty"`
}

// ParseAnswer reads what an integration answers, and checks all of it, but
// that its errors name inputs shown ([Form.Shown]) and that the bot sees what
// it opens. The error is an [*InvalidError].
func ParseAnswer(raw []byte) (*Answer, error) {
	r := &reader{}
	// The form is nearly all of it.
	const around = 4 << 10
	if len(raw) > maxEscape*(MaxFormSize+around) {
		r.addf("form", "must have at most %d bytes", MaxFormSize)
		return nil, r.err()
	}
	v, err := decode(raw)
	if err != nil {
		r.addf("", "%s", err.Error())
		return nil, r.err()
	}
	o := r.object("", v)
	a := &Answer{Result: oneOf(o, "result", ResultForm, ResultErrors, ResultDone)}
	if _, ok := o.get("result", true); ok && a.Result == "" {
		return nil, r.err()
	}
	if n := o.integer("submission", true, MaxSubmissions); n != nil {
		a.Submission = *n
	}
	switch a.Result {
	case ResultForm:
		if form, ok := o.get("form", true); ok {
			if !fits(form, len(raw), MaxFormSize) {
				r.addf("form", "must have at most %d bytes", MaxFormSize)
				return nil, r.err()
			}
			a.Form = r.form("form", form)
		}
	case ResultErrors:
		if a.Submission == 0 {
			r.addf("submission", "a form opened is answered with a form")
		}
		a.Errors = o.errors()
		a.Message = o.text("message", false, maxMessage)
		if len(a.Errors) == 0 && len(a.Message) == 0 {
			r.addf("errors", "errors, message or both are required")
		}
	case ResultDone:
		a.Message = o.text("message", false, maxMessage)
		a.Open = o.open()
	}
	o.end()
	if err = r.err(); err != nil {
		return nil, err
	}
	return a, nil
}

// errors reads the errors by input.
func (o *object) errors() map[string]Text {
	v, ok := o.get("errors", false)
	if !ok {
		return nil
	}
	c := o.r.object(o.at("errors"), v)
	out := map[string]Text{}
	for _, id := range slices.Sorted(maps.Keys(c.fields)) {
		if !idPattern.MatchString(id) {
			o.r.addf(o.at("errors"), "%q is not the id of an input", cut(id))
			continue
		}
		out[id] = c.text(id, true, maxMessage)
	}
	return out
}

// open reads what to open at the end.
func (o *object) open() *Open {
	v, ok := o.get("open", false)
	if !ok {
		return nil
	}
	c := o.r.object(o.at("open"), v)
	if _, ok = c.get("type", true); !ok {
		return nil
	}
	out := &Open{Type: oneOf(c, "type", OpenPage, OpenTask, OpenChat, OpenEvent, OpenProject, OpenURL)}
	switch out.Type {
	case OpenPage, OpenTask, OpenChat, OpenEvent, OpenProject:
		out.ID = c.uuid("id", true)
	case OpenURL:
		out.URL = c.str("url", true, maxURL)
		u, err := url.Parse(out.URL)
		if out.URL != "" && (err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil) {
			o.r.addf(c.at("url"), "must be an https:// address")
		}
	default:
		return nil
	}
	c.end()
	return out
}
