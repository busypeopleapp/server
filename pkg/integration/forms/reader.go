package forms

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// maxProblems bounds the problems told at once.
const maxProblems = 50

const (
	problemRequired = "required"
	problemUnknown  = "unknown field"
	localeEnUS      = "en_US"
)

var (
	localePattern = regexp.MustCompile(`^[a-z]{2,3}_[A-Z]{2}$`)
	idPattern     = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	uuidPattern   = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)
)

// reader reads decoded JSON, and collects everything wrong with it.
type reader struct {
	problems []string
}

// object is a JSON object being read: the keys never asked for are unknown.
type object struct {
	r      *reader
	path   string
	fields map[string]any
	asked  map[string]bool
}

// decode reads one JSON document, keeping the numbers as written.
func decode(raw []byte) (any, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, errors.New("not valid JSON")
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("not valid JSON")
	}
	return v, nil
}

// maxEscape is how many times bigger a JSON gets when its characters are
// escaped: < is written \u003c by the encoders safe for HTML.
const maxEscape = 6

// fits tells whether v, read from length bytes of JSON, has at most maxSize
// bytes when written as short as it can be.
func fits(v any, length, maxSize int) bool {
	if length <= maxSize {
		return true
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return false
	}
	// The encoder ends with a line break.
	return b.Len()-1 <= maxSize
}

func (r *reader) addf(path, format string, args ...any) {
	if len(r.problems) >= maxProblems {
		return
	}
	text := fmt.Sprintf(format, args...)
	if path != "" {
		text = path + ": " + text
	}
	r.problems = append(r.problems, text)
}

func (r *reader) err() error {
	if len(r.problems) == 0 {
		return nil
	}
	return &InvalidError{Problems: r.problems}
}

// object reads v as an object; its fields are all missing when it is not.
func (r *reader) object(path string, v any) *object {
	m, ok := v.(map[string]any)
	if !ok {
		r.addf(path, "must be an object")
	}
	return &object{r: r, path: path, fields: m, asked: map[string]bool{}}
}

// at is the path of a field.
func (o *object) at(key string) string {
	if o.path == "" {
		return key
	}
	return o.path + "." + key
}

// get gives a field, and whether it is there; one that is required and
// missing is a problem.
func (o *object) get(key string, required bool) (any, bool) {
	o.asked[key] = true
	v, ok := o.fields[key]
	if required && (!ok || v == nil) {
		if o.fields != nil {
			o.r.addf(o.at(key), problemRequired)
		}
		return nil, false
	}
	return v, ok
}

// end tells the fields nobody asked for.
func (o *object) end() {
	for _, k := range slices.Sorted(maps.Keys(o.fields)) {
		if !o.asked[k] {
			o.r.addf(o.at(cut(k)), problemUnknown)
		}
	}
}

// text reads a text per language, of at most maxLength characters each.
func (o *object) text(key string, required bool, maxLength int) Text {
	v, ok := o.get(key, required)
	if !ok {
		return nil
	}
	return o.r.text(o.at(key), v, maxLength)
}

func (r *reader) text(path string, v any, maxLength int) Text {
	m, ok := v.(map[string]any)
	if !ok {
		r.addf(path, "must be a text per language, such as {\"en_US\": \"...\"}")
		return nil
	}
	out := make(Text, len(m))
	if _, ok = m[localeEnUS]; !ok {
		r.addf(path, "en_US is required")
	}
	for _, k := range slices.Sorted(maps.Keys(m)) {
		if !localePattern.MatchString(k) {
			r.addf(path, "%q is not a locale (such as en_US)", cut(k))
			continue
		}
		s, isString := m[k].(string)
		switch {
		case !isString || s == "":
			r.addf(path+"."+k, "must be a text")
		case utf8.RuneCountInString(s) > maxLength:
			r.addf(path+"."+k, "at most %d characters", maxLength)
		}
		out[k] = s
	}
	return out
}

// str reads a string of at most maxLength characters.
func (o *object) str(key string, required bool, maxLength int) string {
	v, ok := o.get(key, required)
	if !ok {
		return ""
	}
	s, ok := v.(string)
	switch {
	case !ok:
		o.r.addf(o.at(key), "must be a string")
	case required && s == "":
		o.r.addf(o.at(key), problemRequired)
	case utf8.RuneCountInString(s) > maxLength:
		o.r.addf(o.at(key), "at most %d characters", maxLength)
	}
	return s
}

// id reads the id of an input or a button.
func (o *object) id(key string) string {
	v, ok := o.get(key, true)
	if !ok {
		return ""
	}
	s, _ := v.(string)
	if !idPattern.MatchString(s) {
		o.r.addf(o.at(key), "1 to 64 lowercase letters, digits and _, starting with a letter")
		return ""
	}
	return s
}

// uuid reads the id of an item of BusyPeople.
func (o *object) uuid(key string, required bool) string {
	v, ok := o.get(key, required)
	if !ok {
		return ""
	}
	s, _ := v.(string)
	if !uuidPattern.MatchString(s) {
		o.r.addf(o.at(key), "must be a UUID")
		return ""
	}
	return strings.ToLower(s)
}

func (o *object) boolean(key string) bool {
	v, ok := o.get(key, false)
	if !ok {
		return false
	}
	b, ok := v.(bool)
	if !ok {
		o.r.addf(o.at(key), "must be true or false")
	}
	return b
}

// integer reads a whole number from 0 to most; nil when it is missing.
func (o *object) integer(key string, required bool, most int) *int {
	v, ok := o.get(key, required)
	if !ok {
		return nil
	}
	n, ok := number(v)
	if !ok || n != math.Trunc(n) || n < 0 || n > float64(most) {
		o.r.addf(o.at(key), "must be a whole number from 0 to %d", most)
		return nil
	}
	return new(int(n))
}

// list reads an array of 1 to most values.
func (o *object) list(key string, required bool, most int) []any {
	v, ok := o.get(key, required)
	if !ok {
		return nil
	}
	l, ok := v.([]any)
	if !ok || len(l) == 0 || len(l) > most {
		o.r.addf(o.at(key), "must be a list of 1 to %d", most)
		if len(l) > most {
			return nil
		}
	}
	return l
}

// oneOf reads a string among those allowed; empty when it is missing.
func oneOf[T ~string](o *object, key string, allowed ...T) T {
	v, ok := o.get(key, false)
	if !ok {
		return ""
	}
	s, _ := v.(string)
	if !slices.Contains(allowed, T(s)) {
		names := make([]string, len(allowed))
		for i, a := range allowed {
			names[i] = string(a)
		}
		o.r.addf(o.at(key), "must be one of: %s", strings.Join(names, ", "))
		return ""
	}
	return T(s)
}

// number reads a finite number.
func number(v any) (float64, bool) {
	switch n := v.(type) {
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case float64:
		return n, !math.IsNaN(n) && !math.IsInf(n, 0)
	default:
		return 0, false
	}
}

// scalar gives a string, a number or a bool as this package holds them.
func scalar(v any) (any, bool) {
	switch s := v.(type) {
	case string, bool:
		return s, true
	default:
		return number(v)
	}
}

// cut shortens what someone wrote, to name it in a problem.
func cut(s string) string {
	const most = 64
	if utf8.RuneCountInString(s) <= most {
		return s
	}
	return string([]rune(s)[:most]) + "..."
}
