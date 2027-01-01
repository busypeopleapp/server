// Package forms describes the forms that the buttons of a bot's messages
// open, and checks them: the form itself ([Parse], [Form.Validate]), what a
// person fills in ([Form.Check]) and what the integration answers
// ([ParseAnswer]). The server uses the same checks. The protocol folder holds
// the JSON Schema, examples, and test cases for every app. See README.md.
package forms

import (
	"encoding/json"
	"slices"
	"strings"
)

// Version is the version of the forms this package knows.
const Version = 1

// The limits of a form.
const (
	// MaxFormSize bounds a form given in an answer, and MaxButtonFormSize
	// one given in a message's button, in bytes of JSON: without spaces
	// between the values, nor characters escaped that need not be, so that
	// encoding a form again never makes it too big.
	MaxFormSize       = 64 << 10
	MaxButtonFormSize = 8 << 10
	// MaxValuesSize bounds all the values of a submission, in bytes of JSON.
	MaxValuesSize = 256 << 10
	// MaxSubmissions is how many times one form is submitted, its steps
	// included.
	MaxSubmissions = 50
	// MaxGroups, MaxInputs and MaxOptions bound the groups of a form, its
	// inputs, and the choices of a select.
	MaxGroups  = 20
	MaxInputs  = 50
	MaxOptions = 200
	// MaxItems bounds the items of a group, and MaxButtons its buttons.
	MaxItems   = 50
	MaxButtons = 5
	// MaxTextLength bounds the text of one input, in characters.
	MaxTextLength = 16000
	// MaxContextLength bounds [Form.Context], in characters.
	MaxContextLength = 2048
)

// The bounds of the texts, in characters, for each language.
const (
	maxTitle      = 120
	maxLabel      = 120
	maxHelp       = 500
	maxOptionHelp = 300
	maxRuleText   = 200
	maxInfo       = 4000
	maxButton     = 64
	maxMessage    = 300
	maxOptionID   = 128
	maxPattern    = 256
	maxConditions = 50
	maxURL        = 2048
)

// Text is a text per language, keyed by locale (en_US, fr_FR). en_US is
// required. The app shows the person's language, else en_US.
type Text map[string]string

// ItemType is the kind of an item.
type ItemType string

// The inputs.
const (
	TypeText      ItemType = "text"
	TypeMultiline ItemType = "multiline"
	TypeEmail     ItemType = "email"
	TypeURL       ItemType = "url"
	TypePhone     ItemType = "phone"
	TypeNumber    ItemType = "number"
	TypeCheckbox  ItemType = "checkbox"
	TypeSwitch    ItemType = "switch"
	TypeDate      ItemType = "date"
	TypeTime      ItemType = "time"
	TypeDatetime  ItemType = "datetime"
	TypeSelect    ItemType = "select"
	// TypeMember and the next ones are pickers: they choose an item of
	// BusyPeople, that the person and the bot must both see.
	TypeMember  ItemType = "member"
	TypeChat    ItemType = "chat"
	TypeProject ItemType = "project"
	TypeLabel   ItemType = "label"
	TypePage    ItemType = "page"
)

// The other items.
const (
	TypeInfo   ItemType = "info"
	TypeSubmit ItemType = "submit"
	TypeCancel ItemType = "cancel"
)

// Display is how a select shows its options.
type Display string

// The displays.
const (
	DisplayMenu    Display = "menu"
	DisplayOptions Display = "options"
)

// Style is how a submit button looks; plain when empty.
type Style string

// The styles.
const (
	StylePrimary Style = "primary"
	StyleDanger  Style = "danger"
	StyleInfo    Style = "info"
)

// Callout is the frame of an info; none when empty.
type Callout string

// The callouts.
const (
	CalloutInfo    Callout = "info"
	CalloutTip     Callout = "tip"
	CalloutWarning Callout = "warning"
	CalloutDanger  Callout = "danger"
	CalloutSuccess Callout = "success"
)

// Rule is what a value breaks.
type Rule string

// The rules, in the order an input shows them.
const (
	RuleRequired  Rule = "required"
	RuleFormat    Rule = "format"
	RuleMinLength Rule = "min_length"
	RuleMaxLength Rule = "max_length"
	RulePattern   Rule = "pattern"
	RuleMin       Rule = "min"
	RuleMax       Rule = "max"
	RuleStep      Rule = "step"
	RuleMinItems  Rule = "min_items"
	RuleMaxItems  Rule = "max_items"
)

// The rules no message of the form replaces.
const (
	// RuleNotFound is an item chosen that the person does not see.
	RuleNotFound Rule = "not_found"
	// RuleBotAccess is an item chosen that the bot does not see.
	RuleBotAccess Rule = "bot_access"
	// RuleUnknown is a value for an input the form does not have.
	RuleUnknown Rule = "unknown"
)

// The dates that follow the moment, for the min and max of [Rules].
const (
	// Today is the person's day, for a date.
	Today = "today"
	// Now is the moment, for a datetime.
	Now = "now"
)

// Form is a form: groups of inputs, texts and buttons.
type Form struct {
	// Version is [Version]; [Form.MarshalJSON] writes it when 0.
	Version     int  `json:"version"`
	Title       Text `json:"title"`
	Description Text `json:"description,omitempty"`
	// Context is the integration's own text, given back in each event. The
	// apps never get it.
	Context string  `json:"context,omitempty"`
	Groups  []Group `json:"groups"`
}

// Group is a part of a form. One with only buttons is the row of buttons.
type Group struct {
	Title       Text `json:"title,omitempty"`
	Description Text `json:"description,omitempty"`
	// Collapsed closes it at first: it needs a title.
	Collapsed bool       `json:"collapsed,omitempty"`
	VisibleIf *Condition `json:"visible_if,omitempty"`
	Items     []Item     `json:"items"`
}

// Item is an input, a text or a button. Its Type says which fields it takes;
// another one is refused.
type Item struct {
	Type ItemType `json:"type"`

	// ID names an input or a submit, unique in the form.
	ID    string `json:"id,omitempty"`
	Label Text   `json:"label,omitempty"`
	// VisibleIf shows it depending on an input placed before it.
	VisibleIf *Condition `json:"visible_if,omitempty"`

	// The fields of every input.

	Placeholder Text `json:"placeholder,omitempty"`
	Help        Text `json:"help,omitempty"`
	// Value is what it starts with: a string, a number, a bool, or the ids
	// ([]string) with Multiple.
	Value    any  `json:"value,omitempty"`
	Required bool `json:"required,omitempty"`
	// Readonly shows the value without letting it change: the integration
	// gets its own Value back, unchecked.
	Readonly bool   `json:"readonly,omitempty"`
	Rules    *Rules `json:"rules,omitempty"`
	// Messages replace the app's texts for the rules broken.
	Messages map[Rule]Text `json:"messages,omitempty"`

	// The fields of a select, and of the pickers for Multiple.

	Multiple bool     `json:"multiple,omitempty"`
	Display  Display  `json:"display,omitempty"`
	Options  []Option `json:"options,omitempty"`
	// Project is the project whose labels a label input shows.
	Project string `json:"project,omitempty"`

	// The fields of an info: light Markdown.

	Text    Text    `json:"text,omitempty"`
	Callout Callout `json:"callout,omitempty"`

	// Icon is beside the label of a submit or a cancel; none when nil.
	Icon *Icon `json:"icon,omitempty"`

	// The fields of a submit.

	Style Style `json:"style,omitempty"`
	// Waiting is shown while the integration works.
	Waiting Text `json:"waiting,omitempty"`
	// Confirm is a question asked before sending.
	Confirm Text `json:"confirm,omitempty"`
	// Validate set to false sends without checking the rules, for Back or
	// Skip.
	Validate *bool `json:"validate,omitempty"`
	// PeopleOnly refuses the button to AI apps.
	PeopleOnly bool `json:"people_only,omitempty"`
}

// Option is a choice of a select.
type Option struct {
	ID          string `json:"id"`
	Label       Text   `json:"label"`
	Description Text   `json:"description,omitempty"`
}

// Rules are what a value must follow. Which ones apply depends on the type.
type Rules struct {
	MinLength *int `json:"min_length,omitempty"`
	MaxLength *int `json:"max_length,omitempty"`
	// Pattern is a regular expression (RE2) the whole text must match.
	Pattern string `json:"pattern,omitempty"`
	// Min and Max are included: a number for a number; a string for a date
	// ([Today] too), a time or a datetime ([Now] too).
	Min any `json:"min,omitempty"`
	Max any `json:"max,omitempty"`
	// Step is counted from Min, else from 0.
	Step     float64 `json:"step,omitempty"`
	MinItems *int    `json:"min_items,omitempty"`
	MaxItems *int    `json:"max_items,omitempty"`
}

// Condition tests an input placed before: one of Equals, In and Filled.
type Condition struct {
	Input string `json:"input"`
	// Equals is a string, a number or a bool.
	Equals any   `json:"equals,omitempty"`
	In     []any `json:"in,omitempty"`
	Filled *bool `json:"filled,omitempty"`
}

// InvalidError tells everything wrong with a form or an answer.
type InvalidError struct {
	Problems []string
}

// Error implements error.
func (e *InvalidError) Error() string {
	return "invalid form: " + strings.Join(e.Problems, "; ")
}

// MarshalJSON writes the form, with its version.
func (f Form) MarshalJSON() ([]byte, error) {
	type plain Form
	if f.Version == 0 {
		f.Version = Version
	}
	return json.Marshal(plain(f))
}

// Validate checks a form as the server does, but the scopes its pickers
// need, and its size: up to [MaxFormSize], [MaxButtonFormSize] for one in a
// button. The error is an [*InvalidError].
func (f Form) Validate() error {
	raw, err := json.Marshal(f)
	if err != nil {
		return &InvalidError{Problems: []string{err.Error()}}
	}
	_, err = Parse(raw, MaxFormSize)
	return err
}

// ForApp is the form as the apps get it: without its context.
func (f Form) ForApp() Form {
	f.Context = ""
	return f
}

// Pickers are the types of the pickers the form has, sorted, once each.
func (f Form) Pickers() []ItemType {
	var out []ItemType
	for _, g := range f.Groups {
		for _, it := range g.Items {
			if it.Type.Picker() {
				out = append(out, it.Type)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Input tells whether the item is one the person fills in.
func (t ItemType) Input() bool {
	switch t {
	case TypeText, TypeMultiline, TypeEmail, TypeURL, TypePhone, TypeNumber, TypeCheckbox, TypeSwitch,
		TypeDate, TypeTime, TypeDatetime, TypeSelect:
		return true
	case TypeMember, TypeChat, TypeProject, TypeLabel, TypePage:
		return true
	case TypeInfo, TypeSubmit, TypeCancel:
		return false
	default:
		return false
	}
}

// Picker tells whether the item chooses items of BusyPeople.
func (t ItemType) Picker() bool {
	switch t { //nolint:exhaustive // the others are no pickers
	case TypeMember, TypeChat, TypeProject, TypeLabel, TypePage:
		return true
	default:
		return false
	}
}

// texts tells whether the value is a text that length rules apply to.
func (t ItemType) texts() bool {
	switch t { //nolint:exhaustive // the others are not
	case TypeText, TypeMultiline, TypeEmail, TypeURL, TypePhone:
		return true
	default:
		return false
	}
}

// boolean tells whether the value is a bool.
func (t ItemType) boolean() bool {
	return t == TypeCheckbox || t == TypeSwitch
}

// button tells whether the item is a button.
func (t ItemType) button() bool {
	return t == TypeSubmit || t == TypeCancel
}
