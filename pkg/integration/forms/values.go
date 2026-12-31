package forms

import (
	"cmp"
	"errors"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Errors of [Form.Check] about the submission itself.
var (
	// ErrInvalidValues is values that are not a JSON object, or too big.
	ErrInvalidValues = errors.New("invalid values")
	// ErrNoSuchButton is a submit button the form does not have, or does not
	// show with these values.
	ErrNoSuchButton = errors.New("no such button")
)

var (
	// emailPattern is what browsers take in an email input.
	emailPattern = regexp.MustCompile("^[a-zA-Z0-9.!#$%&'*+/=?^_`{|}~-]+@" +
		`[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(?:\.[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$`)
	phonePattern = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)
	// datetimePattern keeps to seconds, with an offset.
	datetimePattern = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:Z|[+-]\d\d:\d\d)$`)
)

const (
	dateLayout = "2006-01-02"
	timeLayout = "15:04"
	// stepTolerance forgives how computers write decimals: 0.3 is a multiple
	// of 0.1.
	stepTolerance = 1e-9
)

// Submission is what a person sent.
type Submission struct {
	// Button is the submit button pressed.
	Button string
	// Values are a JSON object, by input id.
	Values []byte
	// Now is the moment, in the person's time zone.
	Now time.Time
}

// Result is a submission checked.
type Result struct {
	// Button is the button pressed.
	Button Item
	// Values are the values to give the integration: without the empty, the
	// hidden and the unknown ones, and with those that are read-only.
	Values map[string]any
	// Broken are the rules broken, by input id, in their order. The values
	// go to the integration only when it is empty.
	Broken map[string][]Rule
	// Picked are the items chosen in pickers, that the person and the bot
	// must both see.
	Picked []Picked
}

// Picked are the items chosen in one picker.
type Picked struct {
	Input string
	Type  ItemType
	IDs   []string
	// Project is the one of a label input.
	Project string
}

// Check checks what a person sent: types, conditions, and rules unless the
// button says otherwise. It does not know who sees the items picked. The
// errors are [ErrInvalidValues] and [ErrNoSuchButton]; rules broken are in
// the result.
func (f Form) Check(s Submission) (*Result, error) {
	given, err := decodeValues(s.Values)
	if err != nil {
		return nil, err
	}
	w := f.walk(given)
	idx := slices.IndexFunc(w.items, func(it Item) bool { return it.Type == TypeSubmit && it.ID == s.Button })
	if idx < 0 {
		return nil, ErrNoSuchButton
	}
	out := &Result{Button: w.items[idx], Values: w.values, Broken: map[string][]Rule{}}
	strict := out.Button.Validate == nil || *out.Button.Validate
	for id := range given {
		if !w.known[id] {
			out.Broken[id] = []Rule{RuleUnknown}
		}
	}
	for _, it := range w.items {
		if !it.Type.Input() || it.Readonly {
			continue
		}
		if broken := it.broken(w.states[it.ID], w.values[it.ID], strict, s.Now); len(broken) > 0 {
			out.Broken[it.ID] = broken
			continue
		}
		if ids := idsOf(w.values[it.ID]); it.Type.Picker() && len(ids) > 0 {
			out.Picked = append(out.Picked, Picked{Input: it.ID, Type: it.Type, IDs: ids, Project: it.Project})
		}
	}
	return out, nil
}

// Shown are the inputs the form shows with these values, a JSON object by
// input id: those an integration may give an error for.
func (f Form) Shown(values []byte) map[string]bool {
	given, err := decodeValues(values)
	if err != nil {
		given = nil
	}
	out := map[string]bool{}
	for _, it := range f.walk(given).items {
		if it.Type.Input() {
			out[it.ID] = true
		}
	}
	return out
}

// Visible is the form without what its conditions hide with these values, a
// JSON object by input id: its groups, inputs, texts and buttons to show. A
// group whose items are all hidden is left out. Check the whole form, not
// this one: the inputs it lacks are unknown to it.
func (f Form) Visible(values []byte) Form {
	given, err := decodeValues(values)
	if err != nil {
		given = nil
	}
	f.Groups = f.walk(given).groups
	return f
}

// walked is a form with values: what it shows, and the value of each input
// shown.
type walked struct {
	items []Item
	// groups are those shown, with only their items shown.
	groups []Group
	values map[string]any
	states map[string]fitState
	// known are the inputs of the form, hidden ones too.
	known map[string]bool
}

// walk evaluates the conditions in order. What is hidden has no value for
// the conditions that follow.
func (f Form) walk(given map[string]any) walked {
	w := walked{values: map[string]any{}, states: map[string]fitState{}, known: map[string]bool{}}
	inputs := map[string]Item{}
	for _, g := range f.Groups {
		groupShown := g.VisibleIf.holds(w.values, inputs)
		first := len(w.items)
		for _, it := range g.Items {
			if it.Type.Input() {
				w.known[it.ID] = true
			}
			if !groupShown || !it.VisibleIf.holds(w.values, inputs) {
				continue
			}
			w.items = append(w.items, it)
			if !it.Type.Input() {
				continue
			}
			inputs[it.ID] = it
			w.take(it, given[it.ID])
		}
		if len(w.items) > first {
			g.Items = slices.Clone(w.items[first:])
			w.groups = append(w.groups, g)
		}
	}
	return w
}

// take keeps the value given for an input shown, or its own when it is
// read-only.
func (w *walked) take(it Item, v any) {
	if it.Readonly {
		v = it.Value
	}
	clean, state := it.fit(v)
	w.states[it.ID] = state
	if state == fitOK || state == fitBadFormat {
		w.values[it.ID] = clean
	}
}

// holds tells whether a condition is true; one that is nil always is.
func (c *Condition) holds(values map[string]any, inputs map[string]Item) bool {
	if c == nil {
		return true
	}
	v, filled := values[c.Input]
	if c.Filled != nil {
		return filled == *c.Filled
	}
	if !filled {
		return false
	}
	it := inputs[c.Input]
	wanted := c.In
	if c.Equals != nil {
		wanted = []any{c.Equals}
	}
	return slices.ContainsFunc(wanted, func(w any) bool {
		if list, ok := v.([]string); ok {
			s, isString := w.(string)
			return isString && slices.Contains(list, s)
		}
		return it.compare(v, w) == 0
	})
}

// fitState is how a value goes with the type of its input.
type fitState int

const (
	fitOK fitState = iota
	// fitEmpty is no value: nothing, spaces only, or an empty list.
	fitEmpty
	// fitWrongType is a value the input can never have.
	fitWrongType
	// fitBadFormat is a text not written as it must be, such as half an
	// email address.
	fitBadFormat
)

// fit gives a value as the integration gets it, and how it goes with the
// type. Rules are not checked.
func (it *Item) fit(v any) (any, fitState) {
	switch {
	case it.Type.boolean():
		// Never empty: one that is missing is off.
		if v == nil {
			return false, fitOK
		}
		b, ok := v.(bool)
		if !ok {
			return nil, fitWrongType
		}
		return b, fitOK
	case v == nil:
		return nil, fitEmpty
	case it.Type == TypeNumber:
		if n, ok := number(v); ok {
			return n, fitOK
		}
		return nil, fitWrongType
	case it.Multiple:
		return it.fitList(v)
	}
	s, ok := v.(string)
	if !ok || !utf8.ValidString(s) {
		return nil, fitWrongType
	}
	if strings.TrimSpace(s) == "" {
		return nil, fitEmpty
	}
	return it.fitString(s)
}

func (it *Item) fitString(s string) (any, fitState) {
	switch it.Type { //nolint:exhaustive // the others are not strings
	case TypeText:
		return s, formatted(!strings.ContainsAny(s, "\r\n"))
	case TypeMultiline:
		return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n"), fitOK
	case TypeEmail:
		s = strings.TrimSpace(s)
		return s, formatted(emailPattern.MatchString(s))
	case TypeURL:
		s = strings.TrimSpace(s)
		u, err := url.Parse(s)
		return s, formatted(err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil)
	case TypePhone:
		s = strings.TrimSpace(s)
		return s, formatted(phonePattern.MatchString(s))
	case TypeDate, TypeTime, TypeDatetime:
		if _, ok := it.moment(s); !ok {
			return nil, fitWrongType
		}
		return s, fitOK
	default:
		id, ok := it.choice(s)
		if !ok {
			return nil, fitWrongType
		}
		return id, fitOK
	}
}

func (it *Item) fitList(v any) (any, fitState) {
	var list []any
	switch l := v.(type) {
	case []any:
		list = l
	case []string:
		for _, s := range l {
			list = append(list, s)
		}
	default:
		return nil, fitWrongType
	}
	if len(list) == 0 {
		return nil, fitEmpty
	}
	out := make([]string, 0, len(list))
	seen := map[string]bool{}
	for _, one := range list {
		s, _ := one.(string)
		id, ok := it.choice(s)
		if !ok || seen[id] {
			return nil, fitWrongType
		}
		seen[id] = true
		out = append(out, id)
	}
	return out, fitOK
}

// choice gives the id of an option, or of an item of BusyPeople.
func (it *Item) choice(s string) (string, bool) {
	if it.Type == TypeSelect {
		return s, slices.ContainsFunc(it.Options, func(o Option) bool { return o.ID == s })
	}
	return strings.ToLower(s), uuidPattern.MatchString(s)
}

// moment reads a date, a time or a datetime.
func (it *Item) moment(s string) (time.Time, bool) {
	layout := dateLayout
	switch it.Type { //nolint:exhaustive // the others are not moments
	case TypeTime:
		layout = timeLayout
	case TypeDatetime:
		if !datetimePattern.MatchString(s) {
			return time.Time{}, false
		}
		layout = time.RFC3339
	}
	t, err := time.Parse(layout, s)
	return t, err == nil && (it.Type == TypeDatetime || t.Format(layout) == s)
}

// compare orders two values of the input, of the same type.
func (it *Item) compare(a, b any) int {
	switch x := a.(type) {
	case float64:
		if y, ok := b.(float64); ok {
			return cmp.Compare(x, y)
		}
	case bool:
		if y, ok := b.(bool); ok && x == y {
			return 0
		}
	case string:
		y, ok := b.(string)
		if !ok {
			return -1
		}
		if it.Type == TypeDatetime {
			at, _ := it.moment(x)
			other, _ := it.moment(y)
			return at.Compare(other)
		}
		return cmp.Compare(x, y)
	}
	return -1
}

// broken gives the rules a value breaks, in their order. Without strict,
// only that it is of the type, and not too long.
func (it *Item) broken(state fitState, v any, strict bool, now time.Time) []Rule {
	switch {
	case state == fitWrongType, state == fitBadFormat && strict:
		return []Rule{RuleFormat}
	case state == fitEmpty:
		if it.Required && strict {
			return []Rule{RuleRequired}
		}
		return nil
	}
	rules := it.Rules
	if rules == nil || !strict {
		rules = &Rules{}
	}
	switch x := v.(type) {
	case bool:
		if strict && it.Required && !x && it.Type == TypeCheckbox {
			return []Rule{RuleRequired}
		}
	case []string:
		return brokenCount(rules, len(x))
	case float64:
		return it.brokenRange(rules, x, now)
	case string:
		if it.Type.texts() {
			return brokenText(rules, x)
		}
		return it.brokenRange(rules, x, now)
	}
	return nil
}

func brokenText(rules *Rules, s string) []Rule {
	var out []Rule
	n := utf8.RuneCountInString(s)
	if rules.MinLength != nil && n < *rules.MinLength {
		out = append(out, RuleMinLength)
	}
	if n > MaxTextLength || rules.MaxLength != nil && n > *rules.MaxLength {
		out = append(out, RuleMaxLength)
	}
	if rules.Pattern != "" {
		if p, err := wholePattern(rules.Pattern); err != nil || !p.MatchString(s) {
			out = append(out, RulePattern)
		}
	}
	return out
}

func brokenCount(rules *Rules, n int) []Rule {
	var out []Rule
	if rules.MinItems != nil && n < *rules.MinItems {
		out = append(out, RuleMinItems)
	}
	if n > MaxOptions || rules.MaxItems != nil && n > *rules.MaxItems {
		out = append(out, RuleMaxItems)
	}
	return out
}

func (it *Item) brokenRange(rules *Rules, v any, now time.Time) []Rule {
	var out []Rule
	if rules.Min != nil && it.compare(v, atMoment(rules.Min, now)) < 0 {
		out = append(out, RuleMin)
	}
	if rules.Max != nil && it.compare(v, atMoment(rules.Max, now)) > 0 {
		out = append(out, RuleMax)
	}
	if n, ok := v.(float64); ok && rules.Step > 0 {
		from, _ := rules.Min.(float64)
		steps := (n - from) / rules.Step
		if math.Abs(steps-math.Round(steps)) > stepTolerance*max(1, math.Abs(steps)) {
			out = append(out, RuleStep)
		}
	}
	return out
}

// atMoment gives a bound that follows the moment as a value.
func atMoment(bound any, now time.Time) any {
	switch bound {
	case Today:
		return now.Format(dateLayout)
	case Now:
		return now.Format(time.RFC3339)
	default:
		return bound
	}
}

func formatted(ok bool) fitState {
	if ok {
		return fitOK
	}
	return fitBadFormat
}

// idsOf gives the ids of a value of a select or a picker.
func idsOf(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []string:
		return x
	default:
		return nil
	}
}

// decodeValues reads the values sent: none when there is nothing.
func decodeValues(raw []byte) (map[string]any, error) {
	if len(raw) == 0 {
		return map[string]any{}, nil
	}
	if len(raw) > MaxValuesSize {
		return nil, ErrInvalidValues
	}
	v, err := decode(raw)
	if err != nil {
		return nil, ErrInvalidValues
	}
	m, ok := v.(map[string]any)
	if !ok && v != nil {
		return nil, ErrInvalidValues
	}
	return m, nil
}
