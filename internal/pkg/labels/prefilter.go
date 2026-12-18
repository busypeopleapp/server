package labels

import (
	"slices"

	"busypeople.tech/server/pkg/types"
)

// Prefilter is a necessary condition of a filter that an index can check:
// a matching item has one of Values, or a value of one of Categories.
// Queries keep only such items before evaluating the filter itself.
type Prefilter struct {
	Values     []types.IDV7
	Categories []types.IDV7
}

// PrefilterArgs are a filter's prefilter as query arguments: nil and nil
// when it cannot narrow (or there is no filter), else non-nil lists.
func PrefilterArgs(f *Filter) ([]types.IDV7, []types.IDV7) {
	p, ok := f.Prefilter()
	if !ok {
		return nil, nil
	}
	values, categories := p.Values, p.Categories
	if values == nil {
		values = []types.IDV7{}
	}
	if categories == nil {
		categories = []types.IDV7{}
	}
	return values, categories
}

// Prefilter is the filter's condition an index can check; false when the
// filter can match items without labels (a `not`, a `category::!*`), so
// nothing can be left out beforehand.
func (f *Filter) Prefilter() (Prefilter, bool) {
	if f == nil {
		return Prefilter{}, false
	}
	switch f.Op {
	case OpTerm:
		switch f.Kind {
		case KindAny:
			return Prefilter{Values: slices.Clone(f.Values)}, true
		case KindSet, KindNone:
			return Prefilter{Categories: []types.IDV7{f.Category}}, true
		case KindUnset:
		}
		return Prefilter{}, false
	case OpAnd:
		// Any argument's condition holds; values narrow more than
		// categories.
		var best Prefilter
		found := false
		for _, arg := range f.Args {
			p, ok := arg.Prefilter()
			if !ok {
				continue
			}
			if !found || (len(best.Values) == 0 && len(p.Values) > 0) {
				best, found = p, true
			}
		}
		return best, found
	case OpOr:
		// Every argument must narrow: their conditions, together.
		var out Prefilter
		for _, arg := range f.Args {
			p, ok := arg.Prefilter()
			if !ok {
				return Prefilter{}, false
			}
			out.Values = append(out.Values, p.Values...)
			out.Categories = append(out.Categories, p.Categories...)
		}
		return out, true
	case OpNot:
	}
	return Prefilter{}, false
}
