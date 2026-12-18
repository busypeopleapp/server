package labels_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/pkg/types"
)

// fixture is a scope's categories: priority (single value: high, low),
// area (several: api, web, ops) and status (single: blocked).
type fixture struct {
	categories                     []labels.Category
	priority, area, status         types.IDV7
	high, low, api, web, ops, stop types.IDV7
}

func newFixture() fixture {
	id := types.NewIDV7Random
	f := fixture{
		priority: id(), area: id(), status: id(),
		high: id(), low: id(), api: id(), web: id(), ops: id(), stop: id(),
	}
	value := func(category, v types.IDV7, name string, position int32) labels.Value {
		return labels.Value{ID: v, Category: category, Name: name, Position: position}
	}
	f.categories = []labels.Category{
		{ID: f.priority, Name: "priority", Priority: 0, Values: []labels.Value{
			value(f.priority, f.high, "high", 0), value(f.priority, f.low, "low", 1),
		}},
		{ID: f.area, Name: "Area", Priority: 3, Multiple: true, Values: []labels.Value{
			value(f.area, f.api, "api", 0), value(f.area, f.web, "Web", 1), value(f.area, f.ops, "ops", 2),
		}},
		{ID: f.status, Name: "status", Priority: 3, Values: []labels.Value{value(f.status, f.stop, "blocked", 0)}},
	}
	return f
}

// resolve parses and resolves a filter.
func (f fixture) resolve(t *testing.T, filter string) *labels.Filter {
	t.Helper()
	expr, err := labels.Parse(filter)
	require.NoError(t, err, filter)
	out, err := labels.Resolve(expr, f.categories)
	require.NoError(t, err, filter)
	return out
}

func Test_Resolve(t *testing.T) {
	f := newFixture()

	t.Run("names resolve whatever their case", func(t *testing.T) {
		got := f.resolve(t, "AREA::[WEB, api, web] and not Priority::*")
		assert.Equal(t, &labels.Filter{Op: labels.OpAnd, Args: []*labels.Filter{
			{Op: labels.OpTerm, Category: f.area, Kind: labels.KindAny, Values: []types.IDV7{f.web, f.api}},
			{Op: labels.OpNot, Args: []*labels.Filter{{Op: labels.OpTerm, Category: f.priority, Kind: labels.KindSet}}},
		}}, got)
	})

	t.Run("unknown names are named", func(t *testing.T) {
		for filter, want := range map[string]labels.UnknownError{
			"size::big":             {Category: "size"},
			"area::api or area::db": {Category: "area", Value: "db"},
		} {
			expr, err := labels.Parse(filter)
			require.NoError(t, err)
			_, err = labels.Resolve(expr, f.categories)
			var unknown *labels.UnknownError
			require.ErrorAs(t, err, &unknown, filter)
			assert.Equal(t, want, *unknown, filter)
		}
		_, err := labels.Resolve(&labels.Expr{Category: "size", Kind: labels.KindSet}, f.categories)
		require.ErrorIs(t, err, labels.ErrUnknownCategory)
		_, err = labels.Resolve(&labels.Expr{Category: "area", Values: []string{"db"}}, f.categories)
		require.ErrorIs(t, err, labels.ErrUnknownValue)
	})

	t.Run("labels resolve from category::value", func(t *testing.T) {
		got, err := labels.ResolveLabels([]string{"priority::HIGH", " area::web "}, f.categories)
		require.NoError(t, err)
		assert.Equal(t, []labels.Label{{Category: f.priority, Value: f.high}, {Category: f.area, Value: f.web}}, got)

		_, err = labels.ResolveLabels([]string{"priority"}, f.categories)
		require.ErrorIs(t, err, labels.ErrInvalidLabel)
		_, err = labels.ResolveLabels([]string{"priority::urgent"}, f.categories)
		require.ErrorIs(t, err, labels.ErrUnknownValue)
	})

	t.Run("values become labels in the categories' order", func(t *testing.T) {
		got, err := labels.Labels(f.categories, []types.IDV7{f.web, f.stop, f.api, f.low, f.web})
		require.NoError(t, err)
		assert.Equal(t, []labels.Label{
			{Category: f.priority, Value: f.low},
			{Category: f.area, Value: f.api},
			{Category: f.area, Value: f.web},
			{Category: f.status, Value: f.stop},
		}, got)

		_, err = labels.Labels(f.categories, []types.IDV7{f.high, f.low})
		require.ErrorIs(t, err, labels.ErrSingleValue)
		_, err = labels.Labels(f.categories, []types.IDV7{f.high, types.NewIDV7Random()})
		require.ErrorIs(t, err, labels.ErrNoSuchValue)
	})
}

func Test_Filter_Match(t *testing.T) {
	f := newFixture()
	items := map[string][]labels.Label{
		"none": nil,
		"high": {{Category: f.priority, Value: f.high}},
		"low api web": {
			{Category: f.priority, Value: f.low},
			{Category: f.area, Value: f.api},
			{Category: f.area, Value: f.web},
		},
		"web":         {{Category: f.area, Value: f.web}},
		"ops blocked": {{Category: f.area, Value: f.ops}, {Category: f.status, Value: f.stop}},
	}
	for filter, want := range map[string][]string{
		"priority::high":                 {"high"},
		"area::[api, ops]":               {"low api web", "ops blocked"},
		"area::*":                        {"low api web", "web", "ops blocked"},
		"area::!*":                       {"none", "high"},
		"not area::*":                    {"none", "high"},
		"area::![web]":                   {"ops blocked"},
		"not area::[web]":                {"none", "high", "ops blocked"},
		"area::![ops]":                   {"low api web", "web"},
		"priority::!* and area::web":     {"web"},
		"priority::* or status::*":       {"high", "low api web", "ops blocked"},
		"not (priority::* or status::*)": {"none", "web"},
		"area::web and (priority::low or not priority::*)": {"low api web", "web"},
	} {
		filter := f.resolve(t, filter)
		var got []string
		for _, name := range []string{"none", "high", "low api web", "web", "ops blocked"} {
			if filter.Match(items[name]) {
				got = append(got, name)
			}
		}
		assert.Equal(t, want, got, filter)
	}
	var none *labels.Filter
	assert.True(t, none.Match(nil))
}

func Test_Filter_JSON(t *testing.T) {
	f := newFixture()

	t.Run("filters round-trip through the JSON labels_match reads", func(t *testing.T) {
		filter := f.resolve(t, "priority::!* and (area::![api, web] or status::blocked) and not area::*")
		raw, err := json.Marshal(filter)
		require.NoError(t, err)
		var back labels.Filter
		require.NoError(t, json.Unmarshal(raw, &back))
		assert.Equal(t, filter, &back)
	})

	t.Run("the JSON is the documented one", func(t *testing.T) {
		raw, err := json.Marshal(f.resolve(t, "area::![api] or not priority::*"))
		require.NoError(t, err)
		assert.JSONEq(t, `{"op":"or","args":[
{"op":"none","category":"`+f.area.String()+`","values":["`+f.api.String()+`"]},
{"op":"not","arg":{"op":"set","category":"`+f.priority.String()+`"}}]}`, string(raw))
	})

	t.Run("invalid JSON is refused", func(t *testing.T) {
		category := `"category":"` + f.area.String() + `"`
		for _, in := range []string{
			`{"op":"and","args":[{"op":"set",` + category + `}]}`,
			`{"op":"not"}`,
			`{"op":"set"}`,
			`{"op":"any",` + category + `}`,
			`{"op":"set",` + category + `,"values":["` + f.api.String() + `"]}`,
			`{"op":"maybe",` + category + `}`,
			`[]`,
		} {
			var out labels.Filter
			assert.Error(t, json.Unmarshal([]byte(in), &out), in)
		}
	})
}

func Test_Filter_Without(t *testing.T) {
	f := newFixture()
	names := func(filter *labels.Filter) string {
		if expr := filter.Names(f.categories); expr != nil {
			return expr.String()
		}
		return ""
	}
	filter := f.resolve(t, "priority::high and (area::[api, web] or area::![web]) and not status::blocked")

	assert.Equal(t, "priority::high and (Area::[api, Web] or Area::![Web]) and not status::blocked", names(filter))
	assert.Equal(t, "priority::high and (Area::api or Area::*) and not status::blocked", names(filter.Without(f.web)))
	assert.Equal(t, "priority::high and not status::blocked", names(filter.Without(f.area)))
	assert.Equal(t, "priority::high and (Area::[api, Web] or Area::![Web])", names(filter.Without(f.stop)))
	assert.Equal(t, "Area::[api, Web] or Area::![Web]", names(filter.Without(f.high).Without(f.status)))
	assert.Nil(t, f.resolve(t, "status::blocked").Without(f.stop))
	assert.Equal(t, filter, filter.Without(types.NewIDV7Random()))

	t.Run("names leave out what no longer exists", func(t *testing.T) {
		categories := []labels.Category{f.categories[0], f.categories[1]}
		categories[1].Values = categories[1].Values[:1]
		got := filter.Names(categories)
		require.NotNil(t, got)
		assert.Equal(t, "priority::high and (Area::api or Area::*)", got.String())
	})
}
