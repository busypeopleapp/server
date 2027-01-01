package forms

import (
	"fmt"
	"regexp"
)

// Parse reads a form, of at most maxSize bytes, and checks all of it. The
// error is an [*InvalidError] with every problem, each starting with the
// path of its field (groups[0].items[1].label).
func Parse(raw []byte, maxSize int) (*Form, error) {
	return ParseAt("", raw, maxSize)
}

// ParseAt is [Parse] for a form that is a field of something: the problems
// start with its path.
func ParseAt(path string, raw []byte, maxSize int) (*Form, error) {
	r := &reader{}
	var v any
	var err error
	// Past the first bound, it is not even read.
	tooBig := len(raw) > maxEscape*maxSize
	if !tooBig {
		if v, err = decode(raw); err != nil {
			r.addf(path, "%s", err.Error())
			return nil, r.err()
		}
		tooBig = !fits(v, len(raw), maxSize)
	}
	if tooBig {
		r.addf(path, "a form must have at most %d bytes", maxSize)
		return nil, r.err()
	}
	f := r.form(path, v)
	if err = r.err(); err != nil {
		return nil, err
	}
	return f, nil
}

// builder is what is known of a form while its groups are read, in order.
type builder struct {
	// ids are those of the inputs and the buttons.
	ids map[string]bool
	// before are the inputs read, that the conditions which follow may test.
	before map[string]*Item
	inputs int
	submit bool
}

// form reads a form.
func (r *reader) form(path string, v any) *Form {
	o := r.object(path, v)
	f := &Form{Version: Version}
	if version, ok := o.get("version", true); ok {
		if n, isNumber := number(version); !isNumber || n != Version {
			r.addf(o.at("version"), "must be %d", Version)
		}
	}
	f.Title = o.text("title", true, maxTitle)
	f.Description = o.text("description", false, maxHelp)
	f.Context = o.str("context", false, MaxContextLength)
	b := &builder{ids: map[string]bool{}, before: map[string]*Item{}}
	groups := o.list("groups", true, MaxGroups)
	for n, g := range groups {
		f.Groups = append(f.Groups, r.group(fmt.Sprintf("%s[%d]", o.at("groups"), n), g, b))
	}
	o.end()
	if len(groups) > 0 && !b.submit {
		r.addf(o.at("groups"), "a form needs a submit button")
	}
	if b.inputs > MaxInputs {
		r.addf(o.at("groups"), "at most %d inputs in a form", MaxInputs)
	}
	return f
}

func (r *reader) group(path string, v any, b *builder) Group {
	o := r.object(path, v)
	g := Group{
		Title:       o.text("title", false, maxTitle),
		Description: o.text("description", false, maxHelp),
		Collapsed:   o.boolean("collapsed"),
		VisibleIf:   o.condition(b),
	}
	if g.Collapsed && len(g.Title) == 0 {
		r.addf(o.at("collapsed"), "needs a title")
	}
	buttons := 0
	for n, item := range o.list("items", true, MaxItems) {
		it := r.item(fmt.Sprintf("%s[%d]", o.at("items"), n), item, b)
		if it.Type.button() {
			buttons++
		}
		g.Items = append(g.Items, it)
	}
	if buttons > MaxButtons {
		r.addf(o.at("items"), "at most %d buttons in a group", MaxButtons)
	}
	o.end()
	return g
}

func (r *reader) item(path string, v any, b *builder) Item {
	o := r.object(path, v)
	t, ok := o.get("type", true)
	if !ok {
		return Item{}
	}
	name, _ := t.(string)
	it := Item{Type: ItemType(name)}
	switch {
	case it.Type.Input():
		o.input(&it, b)
	case it.Type == TypeInfo:
		it.Text = o.text("text", true, maxInfo)
		it.Callout = oneOf(o, "callout", CalloutInfo, CalloutTip, CalloutWarning, CalloutDanger, CalloutSuccess)
		it.VisibleIf = o.condition(b)
	case it.Type == TypeSubmit:
		o.submit(&it, b)
	case it.Type == TypeCancel:
		it.Icon = o.icon("icon")
	default:
		r.addf(o.at("type"), "unknown type")
		return it
	}
	o.end()
	return it
}

func (o *object) submit(it *Item, b *builder) {
	it.ID = o.uniqueID(b)
	it.Label = o.text("label", true, maxButton)
	it.Style = oneOf(o, "style", StylePrimary, StyleDanger, StyleInfo)
	it.Icon = o.icon("icon")
	it.Waiting = o.text("waiting", false, maxLabel)
	it.Confirm = o.text("confirm", false, maxMessage)
	if _, ok := o.get("validate", false); ok {
		it.Validate = new(o.boolean("validate"))
	}
	it.PeopleOnly = o.boolean("people_only")
	it.VisibleIf = o.condition(b)
	b.submit = true
}

// input reads an input, and lets the conditions that follow test it.
func (o *object) input(it *Item, b *builder) {
	it.ID = o.uniqueID(b)
	it.Label = o.text("label", true, maxLabel)
	it.Placeholder = o.text("placeholder", false, maxLabel)
	it.Help = o.text("help", false, maxHelp)
	it.Required = o.boolean("required")
	it.Readonly = o.boolean("readonly")
	it.VisibleIf = o.condition(b)
	if it.Type == TypeSelect || it.Type.Picker() {
		it.Multiple = o.boolean("multiple")
	}
	if it.Type == TypeSelect {
		it.Display = oneOf(o, "display", DisplayMenu, DisplayOptions)
		it.Options = o.options()
	}
	if it.Type == TypeLabel {
		it.Project = o.uuid("project", true)
	}
	it.Rules = o.rules(it)
	it.Messages = o.messages()
	if v, ok := o.get("value", false); ok {
		clean, state := it.fit(v)
		if state == fitWrongType || state == fitBadFormat {
			o.r.addf(o.at("value"), "is not a value of this %s", it.Type)
		} else {
			it.Value = clean
		}
	}
	b.inputs++
	if it.ID != "" {
		b.before[it.ID] = it
	}
}

func (o *object) uniqueID(b *builder) string {
	id := o.id("id")
	if id == "" {
		return ""
	}
	if b.ids[id] {
		o.r.addf(o.at("id"), "%q is used twice", id)
	}
	b.ids[id] = true
	return id
}

func (o *object) options() []Option {
	list := o.list("options", true, MaxOptions)
	out := make([]Option, 0, len(list))
	ids := map[string]bool{}
	for n, v := range list {
		c := o.r.object(fmt.Sprintf("%s[%d]", o.at("options"), n), v)
		opt := Option{
			ID:          c.str("id", true, maxOptionID),
			Label:       c.text("label", true, maxLabel),
			Description: c.text("description", false, maxOptionHelp),
		}
		c.end()
		if opt.ID != "" && ids[opt.ID] {
			o.r.addf(c.at("id"), "%q is used twice", cut(opt.ID))
		}
		ids[opt.ID] = true
		out = append(out, opt)
	}
	return out
}

// messages reads the texts that replace the app's, per rule.
func (o *object) messages() map[Rule]Text {
	v, ok := o.get("messages", false)
	if !ok {
		return nil
	}
	m := o.r.object(o.at("messages"), v)
	out := make(map[Rule]Text)
	for _, rule := range []Rule{
		RuleRequired, RuleFormat, RuleMinLength, RuleMaxLength, RulePattern, RuleMin, RuleMax, RuleStep,
		RuleMinItems, RuleMaxItems,
	} {
		if t := m.text(string(rule), false, maxRuleText); t != nil {
			out[rule] = t
		}
	}
	m.end()
	return out
}

// rules reads the rules of an input: those its type has.
func (o *object) rules(it *Item) *Rules {
	v, ok := o.get("rules", false)
	if !ok {
		return nil
	}
	c := o.r.object(o.at("rules"), v)
	out := &Rules{}
	switch {
	case it.Type.texts():
		out.MinLength = c.integer("min_length", false, MaxTextLength)
		out.MaxLength = c.integer("max_length", false, MaxTextLength)
		c.ordered(out.MinLength, out.MaxLength, "min_length", "max_length")
		out.Pattern = c.pattern()
	case it.Type == TypeNumber:
		out.Min, out.Max = c.bound(it, "min"), c.bound(it, "max")
		if step, has := c.get("step", false); has {
			n, isNumber := number(step)
			if !isNumber || n <= 0 {
				o.r.addf(c.at("step"), "must be a number above 0")
			}
			out.Step = n
		}
	case it.Type == TypeDate, it.Type == TypeTime, it.Type == TypeDatetime:
		out.Min, out.Max = c.bound(it, "min"), c.bound(it, "max")
	case it.Multiple:
		out.MinItems = c.integer("min_items", false, MaxOptions)
		out.MaxItems = c.integer("max_items", false, MaxOptions)
		c.ordered(out.MinItems, out.MaxItems, "min_items", "max_items")
	}
	c.end()
	if out.Min != nil && out.Max != nil && !movingBound(out.Min) && !movingBound(out.Max) &&
		it.compare(out.Min, out.Max) > 0 {
		o.r.addf(c.at("min"), "is above max")
	}
	return out
}

func (o *object) ordered(low, high *int, lowKey, highKey string) {
	if low != nil && high != nil && *low > *high {
		o.r.addf(o.at(lowKey), "is above %s", highKey)
	}
}

// pattern reads a regular expression.
func (o *object) pattern() string {
	if _, ok := o.get("pattern", false); !ok {
		return ""
	}
	p := o.str("pattern", true, maxPattern)
	if _, err := wholePattern(p); err != nil {
		o.r.addf(o.at("pattern"), "is not a regular expression of Go (RE2)")
	}
	return p
}

// bound reads the min or the max of a number, a date or a time.
func (o *object) bound(it *Item, key string) any {
	v, ok := o.get(key, false)
	if !ok {
		return nil
	}
	if it.Type == TypeDate && v == Today || it.Type == TypeDatetime && v == Now {
		return v
	}
	clean, state := it.fit(v)
	if state != fitOK {
		o.r.addf(o.at(key), "is not a value of this %s", it.Type)
		return nil
	}
	return clean
}

// condition reads visible_if: one test of an input placed before.
func (o *object) condition(b *builder) *Condition {
	v, ok := o.get("visible_if", false)
	if !ok {
		return nil
	}
	c := o.r.object(o.at("visible_if"), v)
	out := &Condition{Input: c.id("input")}
	tested := b.before[out.Input]
	if out.Input != "" && tested == nil {
		o.r.addf(c.at("input"), "%q is not an input placed before", out.Input)
	}
	tests := 0
	if equals, has := c.get("equals", false); has {
		tests++
		out.Equals = c.tested("equals", equals, tested)
	}
	if _, has := c.get("in", false); has {
		tests++
		for n, one := range c.list("in", false, maxConditions) {
			out.In = append(out.In, c.tested(fmt.Sprintf("in[%d]", n), one, tested))
		}
	}
	if _, has := c.get("filled", false); has {
		tests++
		out.Filled = new(c.boolean("filled"))
	}
	if tests != 1 {
		o.r.addf(c.path, "needs one of equals, in and filled")
	}
	c.end()
	return out
}

// tested reads a value an input is compared with: one it can have.
func (o *object) tested(key string, v any, input *Item) any {
	s, ok := scalar(v)
	if !ok {
		o.r.addf(o.at(key), "must be a string, a number, true or false")
		return nil
	}
	if input == nil {
		return s
	}
	one := *input
	one.Multiple = false
	clean, state := one.fit(v)
	if state != fitOK {
		o.r.addf(o.at(key), "is not a value of the input %q", input.ID)
		return nil
	}
	return clean
}

// wholePattern compiles a pattern that the whole text must match.
func wholePattern(p string) (*regexp.Regexp, error) {
	if _, err := regexp.Compile(p); err != nil {
		return nil, err
	}
	return regexp.Compile(`^(?:` + p + `)$`)
}

// movingBound tells whether a bound follows the moment.
func movingBound(v any) bool {
	return v == Today || v == Now
}
