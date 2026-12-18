package labels

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"

	"busypeople.tech/server/pkg/types"
)

var (
	// ErrUnknownCategory is a filter or label naming no category of the
	// scope.
	ErrUnknownCategory = errors.New("unknown label category")
	// ErrUnknownValue is a filter or label naming no value of its
	// category.
	ErrUnknownValue = errors.New("unknown label value")
	// ErrInvalidLabel is a label that is not `category::value`.
	ErrInvalidLabel = errors.New("invalid label")
)

// UnknownError names what a filter or label references and the scope does
// not have: a category, or a value of a category (Value set). It is an
// [ErrUnknownCategory] or an [ErrUnknownValue].
type UnknownError struct {
	Category string
	Value    string
}

// Error describes the error.
func (e *UnknownError) Error() string {
	if e.Value == "" {
		return fmt.Sprintf("%s: %s", ErrUnknownCategory, e.Category)
	}
	return fmt.Sprintf("%s: %s::%s", ErrUnknownValue, e.Category, e.Value)
}

// Unwrap is [ErrUnknownCategory] or [ErrUnknownValue].
func (e *UnknownError) Unwrap() error {
	if e.Value == "" {
		return ErrUnknownCategory
	}
	return ErrUnknownValue
}

// Filter is a filter resolved to ids, as stored and as the labels_match
// SQL function reads it once marshaled to JSON. Its shape is the one of
// [Expr].
type Filter struct {
	Op       Op
	Args     []*Filter
	Category types.IDV7
	Kind     Kind
	Values   []types.IDV7
}

// Resolve resolves a parsed filter against a scope's categories, names
// compared whatever their case. Unknown names are [*UnknownError]. A nil
// expression is a nil filter.
func Resolve(expr *Expr, categories []Category) (*Filter, error) {
	if expr == nil {
		return nil, nil //nolint:nilnil // No filter.
	}
	if expr.Op != OpTerm {
		out := &Filter{Op: expr.Op, Args: make([]*Filter, 0, len(expr.Args))}
		for _, arg := range expr.Args {
			resolved, err := Resolve(arg, categories)
			if err != nil {
				return nil, err
			}
			out.Args = append(out.Args, resolved)
		}
		return out, nil
	}
	category, ok := findCategory(categories, expr.Category)
	if !ok {
		return nil, &UnknownError{Category: expr.Category}
	}
	out := &Filter{Op: OpTerm, Category: category.ID, Kind: expr.Kind}
	for _, name := range expr.Values {
		value, found := findValue(category, name)
		if !found {
			return nil, &UnknownError{Category: expr.Category, Value: name}
		}
		if !slices.Contains(out.Values, value.ID) {
			out.Values = append(out.Values, value.ID)
		}
	}
	return out, nil
}

// ResolveLabels resolves `category::value` labels against a scope's
// categories. A label that is not of that form is an [ErrInvalidLabel];
// unknown names are [*UnknownError].
func ResolveLabels(labels []string, categories []Category) ([]Label, error) {
	out := make([]Label, 0, len(labels))
	for _, l := range labels {
		categoryName, valueName, ok := strings.Cut(norm.NFC.String(strings.TrimSpace(l)), "::")
		if !ok {
			return nil, fmt.Errorf("%w: %s", ErrInvalidLabel, l)
		}
		category, found := findCategory(categories, categoryName)
		if !found {
			return nil, &UnknownError{Category: categoryName}
		}
		value, found := findValue(category, valueName)
		if !found {
			return nil, &UnknownError{Category: categoryName, Value: valueName}
		}
		out = append(out, Label{Category: category.ID, Value: value.ID})
	}
	return out, nil
}

// Names is the filter with the current names of the scope's categories,
// to show it. What no longer exists is left out, as [Filter.Without]
// does; nil when nothing is left.
func (f *Filter) Names(categories []Category) *Expr {
	if f == nil {
		return nil
	}
	if f.Op != OpTerm {
		var args []*Expr
		for _, arg := range f.Args {
			if named := arg.Names(categories); named != nil {
				args = append(args, named)
			}
		}
		return rebuild(f.Op, args)
	}
	i := slices.IndexFunc(categories, func(c Category) bool { return c.ID == f.Category })
	if i < 0 {
		return nil
	}
	out := &Expr{Op: OpTerm, Category: categories[i].Name, Kind: f.Kind}
	for _, id := range f.Values {
		j := slices.IndexFunc(categories[i].Values, func(v Value) bool { return v.ID == id })
		if j >= 0 {
			out.Values = append(out.Values, categories[i].Values[j].Name)
		}
	}
	switch {
	case f.Kind == KindAny && len(out.Values) == 0:
		return nil
	case f.Kind == KindNone && len(out.Values) == 0:
		out.Kind = KindSet
	}
	return out
}

// Without is the filter without a deleted category or value (id): terms
// on the category go, the value leaves lists, a `category::[...]` whose
// list empties goes and a `category::![...]` becomes `category::*`. Operators left with no argument go, with one become it. Nil
// when nothing is left.
func (f *Filter) Without(id types.IDV7) *Filter {
	if f == nil {
		return nil
	}
	if f.Op != OpTerm {
		var args []*Filter
		for _, arg := range f.Args {
			if kept := arg.Without(id); kept != nil {
				args = append(args, kept)
			}
		}
		return rebuildFilter(f.Op, args)
	}
	if f.Category == id {
		return nil
	}
	if !slices.Contains(f.Values, id) {
		return f
	}
	values := slices.DeleteFunc(slices.Clone(f.Values), func(v types.IDV7) bool { return v == id })
	switch {
	case len(values) > 0:
		return &Filter{Op: OpTerm, Category: f.Category, Kind: f.Kind, Values: values}
	case f.Kind == KindNone:
		return &Filter{Op: OpTerm, Category: f.Category, Kind: KindSet}
	}
	return nil
}

// IDs are the categories and values the filter names, each once, in the
// order met.
func (f *Filter) IDs() []types.IDV7 {
	var out []types.IDV7
	add := func(id types.IDV7) {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	var walk func(f *Filter)
	walk = func(f *Filter) {
		if f == nil {
			return
		}
		if f.Op != OpTerm {
			for _, arg := range f.Args {
				walk(arg)
			}
			return
		}
		add(f.Category)
		for _, v := range f.Values {
			add(v)
		}
	}
	walk(f)
	return out
}

// Remap is the filter with its categories and values replaced through
// `ids` (old id to new id), the others kept; the filter itself when none
// changes.
func (f *Filter) Remap(ids map[types.IDV7]types.IDV7) *Filter {
	if f == nil {
		return nil
	}
	if f.Op != OpTerm {
		args := make([]*Filter, len(f.Args))
		changed := false
		for k, arg := range f.Args {
			args[k] = arg.Remap(ids)
			changed = changed || args[k] != arg
		}
		if !changed {
			return f
		}
		return &Filter{Op: f.Op, Args: args}
	}
	out := *f
	changed := false
	if id, ok := ids[f.Category]; ok {
		out.Category, changed = id, true
	}
	if slices.ContainsFunc(f.Values, func(v types.IDV7) bool { _, ok := ids[v]; return ok }) {
		out.Values = make([]types.IDV7, len(f.Values))
		for k, v := range f.Values {
			out.Values[k] = v
			if id, ok := ids[v]; ok {
				out.Values[k] = id
			}
		}
		changed = true
	}
	if !changed {
		return f
	}
	return &out
}

// Match tells whether an item with these labels matches the filter, as
// labels_match does in SQL. A nil filter matches everything.
func (f *Filter) Match(labels []Label) bool {
	if f == nil {
		return true
	}
	switch f.Op {
	case OpAnd:
		for _, arg := range f.Args {
			if !arg.Match(labels) {
				return false
			}
		}
		return true
	case OpOr:
		return slices.ContainsFunc(f.Args, func(arg *Filter) bool { return arg.Match(labels) })
	case OpNot:
		return !f.Args[0].Match(labels)
	case OpTerm:
	}
	set := slices.ContainsFunc(labels, func(l Label) bool { return l.Category == f.Category })
	listed := slices.ContainsFunc(labels, func(l Label) bool { return slices.Contains(f.Values, l.Value) })
	switch f.Kind {
	case KindSet:
		return set
	case KindUnset:
		return !set
	case KindNone:
		return set && !listed
	case KindAny:
	}
	return listed
}

// MarshalJSON writes the filter as labels_match reads it (see the
// labels migration).
func (f *Filter) MarshalJSON() ([]byte, error) {
	return json.Marshal(toJSON(f))
}

// UnmarshalJSON reads a filter MarshalJSON wrote, checking its shape and
// limits.
func (f *Filter) UnmarshalJSON(data []byte) error {
	var in filterJSON
	if err := json.Unmarshal(data, &in); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidFilter, err)
	}
	terms := 0
	out, err := fromJSON(&in, 0, &terms)
	if err != nil {
		return err
	}
	*f = *out
	return nil
}

// JSON operators.
const (
	jsonAnd   = "and"
	jsonOr    = "or"
	jsonNot   = "not"
	jsonSet   = "set"
	jsonUnset = "unset"
	jsonAny   = "any"
	jsonNone  = "none"
)

// maxJSONDepth bounds the nesting of a stored filter: parentheses and
// `not`s.
const maxJSONDepth = 64

// filterJSON is the JSON form of a filter.
type filterJSON struct {
	Op       string        `json:"op"`
	Args     []*filterJSON `json:"args,omitempty"`
	Arg      *filterJSON   `json:"arg,omitempty"`
	Category *types.IDV7   `json:"category,omitempty"`
	Values   []types.IDV7  `json:"values,omitempty"`
}

// kindOps are the JSON operators of term kinds.
var kindOps = map[Kind]string{KindSet: jsonSet, KindUnset: jsonUnset, KindAny: jsonAny, KindNone: jsonNone}

// toJSON is the JSON form of a filter.
func toJSON(f *Filter) *filterJSON {
	switch f.Op {
	case OpAnd, OpOr:
		out := &filterJSON{Op: jsonAnd}
		if f.Op == OpOr {
			out.Op = jsonOr
		}
		for _, arg := range f.Args {
			out.Args = append(out.Args, toJSON(arg))
		}
		return out
	case OpNot:
		return &filterJSON{Op: jsonNot, Arg: toJSON(f.Args[0])}
	case OpTerm:
	}
	return &filterJSON{Op: kindOps[f.Kind], Category: new(f.Category), Values: f.Values}
}

// fromJSON reads the JSON form of a filter, with the parser's limits.
func fromJSON(in *filterJSON, depth int, terms *int) (*Filter, error) {
	invalid := func(why string) error { return fmt.Errorf("%w: %s", ErrInvalidFilter, why) }
	if in == nil {
		return nil, invalid("missing operand")
	}
	if depth > maxJSONDepth {
		return nil, ErrFilterTooDeep
	}
	switch in.Op {
	case jsonAnd, jsonOr:
		if len(in.Args) < 2 {
			return nil, invalid("an operator needs two operands")
		}
		out := &Filter{Op: OpAnd}
		if in.Op == jsonOr {
			out.Op = OpOr
		}
		for _, arg := range in.Args {
			parsed, err := fromJSON(arg, depth+1, terms)
			if err != nil {
				return nil, err
			}
			out.Args = append(out.Args, parsed)
		}
		return out, nil
	case jsonNot:
		arg, err := fromJSON(in.Arg, depth+1, terms)
		if err != nil {
			return nil, err
		}
		return &Filter{Op: OpNot, Args: []*Filter{arg}}, nil
	}
	return termFromJSON(in, terms)
}

// termFromJSON reads the JSON form of a term, counting it.
func termFromJSON(in *filterJSON, terms *int) (*Filter, error) {
	kind, found := Kind(0), false
	for k, op := range kindOps {
		if op == in.Op {
			kind, found = k, true
		}
	}
	if !found || in.Category == nil {
		return nil, fmt.Errorf("%w: unknown term", ErrInvalidFilter)
	}
	listed := kind == KindAny || kind == KindNone
	if listed != (len(in.Values) > 0) || len(in.Values) > MaxFilterValues {
		return nil, ErrFilterList
	}
	*terms += max(1, len(in.Values))
	if *terms > MaxFilterTerms {
		return nil, ErrFilterTooComplex
	}
	return &Filter{Op: OpTerm, Category: *in.Category, Kind: kind, Values: in.Values}, nil
}

// rebuild is an operator over what is left of its arguments.
func rebuild(op Op, args []*Expr) *Expr {
	switch {
	case len(args) == 0:
		return nil
	case op == OpNot:
		return &Expr{Op: OpNot, Args: args}
	case len(args) == 1:
		return args[0]
	}
	return &Expr{Op: op, Args: args}
}

// rebuildFilter is [rebuild] for filters.
func rebuildFilter(op Op, args []*Filter) *Filter {
	switch {
	case len(args) == 0:
		return nil
	case op == OpNot:
		return &Filter{Op: OpNot, Args: args}
	case len(args) == 1:
		return args[0]
	}
	return &Filter{Op: op, Args: args}
}

// findCategory finds a category by name, whatever its case.
func findCategory(categories []Category, name string) (Category, bool) {
	for _, c := range categories {
		if strings.EqualFold(c.Name, name) {
			return c, true
		}
	}
	return Category{}, false
}

// findValue finds a value of a category by name, whatever its case.
func findValue(category Category, name string) (Value, bool) {
	for _, v := range category.Values {
		if strings.EqualFold(v.Name, name) {
			return v, true
		}
	}
	return Value{}, false
}
