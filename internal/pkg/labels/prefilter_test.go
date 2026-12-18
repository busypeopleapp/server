package labels_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/pkg/types"
)

func Test_Filter_Prefilter(t *testing.T) {
	f := newFixture()
	ids := func(v ...types.IDV7) []types.IDV7 { return v }

	t.Run("filters that need a label narrow", func(t *testing.T) {
		for filter, want := range map[string]labels.Prefilter{
			"area::[api, web]":                      {Values: ids(f.api, f.web)},
			"area::*":                               {Categories: ids(f.area)},
			"area::![web]":                          {Categories: ids(f.area)},
			"priority::* and area::api":             {Values: ids(f.api)},
			"not status::* and priority::high":      {Values: ids(f.high)},
			"priority::high or area::*":             {Values: ids(f.high), Categories: ids(f.area)},
			"(area::api or area::web) and not x::*": {Values: ids(f.api, f.web)},
		} {
			expr, err := labels.Parse(filter)
			require.NoError(t, err)
			expr = stripUnknown(expr)
			resolved, err := labels.Resolve(expr, f.categories)
			require.NoError(t, err, filter)
			got, ok := resolved.Prefilter()
			require.True(t, ok, filter)
			assert.Equal(t, want, got, filter)
		}
	})

	t.Run("filters that match items without labels do not", func(t *testing.T) {
		for _, filter := range []string{"area::!*", "not area::api", "area::api or priority::!*"} {
			_, ok := f.resolve(t, filter).Prefilter()
			assert.False(t, ok, filter)
		}
		var none *labels.Filter
		_, ok := none.Prefilter()
		assert.False(t, ok)
	})

	t.Run("a prefilter is always a necessary condition", func(t *testing.T) {
		items := [][]labels.Label{
			nil,
			{{Category: f.priority, Value: f.high}},
			{{Category: f.area, Value: f.api}, {Category: f.area, Value: f.web}},
			{{Category: f.status, Value: f.stop}, {Category: f.priority, Value: f.low}},
		}
		for _, filter := range []string{
			"area::[api, web]", "priority::* and area::api", "priority::high or area::*", "area::![web]",
			"status::blocked and (priority::low or area::api)",
		} {
			resolved := f.resolve(t, filter)
			p, ok := resolved.Prefilter()
			require.True(t, ok, filter)
			for _, item := range items {
				if !resolved.Match(item) {
					continue
				}
				hit := false
				for _, l := range item {
					hit = hit || contains(p.Values, l.Value) || contains(p.Categories, l.Category)
				}
				assert.True(t, hit, "%s keeps every matching item", filter)
			}
		}
	})

	t.Run("query arguments are nil without narrowing, non-nil lists otherwise", func(t *testing.T) {
		values, categories := labels.PrefilterArgs(f.resolve(t, "area::!*"))
		assert.Nil(t, values)
		assert.Nil(t, categories)
		values, categories = labels.PrefilterArgs(f.resolve(t, "area::api"))
		assert.Equal(t, ids(f.api), values)
		assert.Equal(t, []types.IDV7{}, categories)
	})
}

// stripUnknown replaces terms on the category `x`, absent from the
// fixture, by a term on `status`, keeping the shape of the filter.
func stripUnknown(e *labels.Expr) *labels.Expr {
	if e.Op == labels.OpTerm {
		if e.Category == "x" {
			return &labels.Expr{Op: labels.OpTerm, Category: "status", Kind: e.Kind, Values: e.Values}
		}
		return e
	}
	out := &labels.Expr{Op: e.Op}
	for _, a := range e.Args {
		out.Args = append(out.Args, stripUnknown(a))
	}
	return out
}

func contains(ids []types.IDV7, id types.IDV7) bool {
	return slices.Contains(ids, id)
}
