package settings

import (
	"cmp"
	"errors"
	"fmt"
	"time"
)

// SETTING_VALUE_CONTEXT is the i18n context for the labels of setting values
// ([Choice]).
//
//nolint:revive,staticcheck // Exception for xgettext
const SETTING_VALUE_CONTEXT = "setting value"

var (
	// ErrOutOfRange is returned when setting a value below a setting's Min or
	// above its Max.
	ErrOutOfRange = errors.New("value out of range")
	// ErrNotAChoice is returned when setting a value that is none of a
	// setting's Values.
	ErrNotAChoice = errors.New("value is not one of the allowed values")
)

// Choice is one of the values a setting can take, with a label for people.
type Choice struct {
	// Value has the type of the setting's Default.
	Value any
	// Label names the value, registered with
	// `i18n.DefaultLocale.GetC(settings.SETTING_VALUE_CONTEXT, "...")` so it
	// gets extracted for translation; empty when the value speaks for itself.
	Label string
}

// Option is a [Choice] in its string form, as setting values are given out.
type Option struct {
	// Value is the value as a string, as [Setting.Value] gives it.
	Value string
	// Label names the value, untranslated: translate it with
	// [SETTING_VALUE_CONTEXT].
	Label string
}

// Lowest returns the lowest value allowed, in its string form; nil when the
// setting has no Min.
func (s *Specs) Lowest() *string {
	return s.limits.lowest
}

// Highest returns the highest value allowed, in its string form; nil when the
// setting has no Max.
func (s *Specs) Highest() *string {
	return s.limits.highest
}

// Options returns the values the setting can take, in their string form;
// nil when it takes any value of its type.
func (s *Specs) Options() []Option {
	return s.limits.options
}

// limits are the string forms of a setting's Min, Max and Values.
type limits struct {
	lowest  *string
	highest *string
	options []Option
}

// newLimits checks the Min, Max and Values of a setting against its Default
// and returns their string forms.
func newLimits(spec RegisterParams) (limits, error) {
	var res limits
	for _, bound := range []struct {
		value any
		name  string
		dst   **string
		bad   func(int) bool
	}{
		{spec.Min, "min", &res.lowest, func(c int) bool { return c < 0 }},
		{spec.Max, "max", &res.highest, func(c int) bool { return c > 0 }},
	} {
		if bound.value == nil {
			continue
		}
		c, ok := compare(spec.Default, bound.value)
		if !ok {
			return limits{}, fmt.Errorf("%w: %s must be a number, a duration or a time of the default's type",
				ErrInvalidSpec, bound.name)
		}
		if bound.bad(c) {
			return limits{}, fmt.Errorf("%w: the default is out of %s", ErrInvalidSpec, bound.name)
		}
		str, _, _, _ := ParseValue(bound.value)
		*bound.dst = &str
	}
	if spec.Min != nil && spec.Max != nil {
		if c, _ := compare(spec.Min, spec.Max); c > 0 {
			return limits{}, fmt.Errorf("%w: min is above max", ErrInvalidSpec)
		}
	}
	if len(spec.Values) == 0 {
		return res, nil
	}
	defStr, defType, _, _ := ParseValue(spec.Default)
	found := false
	res.options = make([]Option, 0, len(spec.Values))
	for _, choice := range spec.Values {
		str, typ, _, err := ParseValue(choice.Value)
		if err != nil || typ != defType {
			return limits{}, fmt.Errorf("%w: value %v is not of the default's type", ErrInvalidSpec, choice.Value)
		}
		found = found || str == defStr
		res.options = append(res.options, Option{Value: str, Label: choice.Label})
	}
	if !found {
		return limits{}, fmt.Errorf("%w: the default is none of the values", ErrInvalidSpec)
	}
	return res, nil
}

// check tells whether value, of the setting's type, is within its limits.
func (l limits) check(spec RegisterParams, strVal string, value any) error {
	if spec.Min != nil {
		if c, _ := compare(value, spec.Min); c < 0 {
			return fmt.Errorf("%w: below %v", ErrOutOfRange, spec.Min)
		}
	}
	if spec.Max != nil {
		if c, _ := compare(value, spec.Max); c > 0 {
			return fmt.Errorf("%w: above %v", ErrOutOfRange, spec.Max)
		}
	}
	if len(l.options) == 0 {
		return nil
	}
	for _, o := range l.options {
		if o.Value == strVal {
			return nil
		}
	}
	return ErrNotAChoice
}

// compare compares two values of the same ordered setting type; false when
// they are of different types or of a type with no order.
func compare(a, b any) (int, bool) {
	switch av := a.(type) {
	case int8:
		return compareTo(av, b)
	case int16:
		return compareTo(av, b)
	case int32:
		return compareTo(av, b)
	case int64:
		return compareTo(av, b)
	case uint8:
		return compareTo(av, b)
	case uint16:
		return compareTo(av, b)
	case uint32:
		return compareTo(av, b)
	case uint64:
		return compareTo(av, b)
	case float32:
		return compareTo(av, b)
	case float64:
		return compareTo(av, b)
	case time.Duration:
		return compareTo(av, b)
	case time.Time:
		bv, ok := b.(time.Time)
		if !ok {
			return 0, false
		}
		return av.Compare(bv), true
	}
	return 0, false
}

func compareTo[T cmp.Ordered](a T, b any) (int, bool) {
	bv, ok := b.(T)
	if !ok {
		return 0, false
	}
	return cmp.Compare(a, bv), true
}
