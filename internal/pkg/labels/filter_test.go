package labels_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/labels"
)

func Test_Parse(t *testing.T) {
	t.Run("filters print back in their canonical form", func(t *testing.T) {
		for in, want := range map[string]string{
			"priority::high":             "priority::high",
			"priority::[high]":           "priority::high",
			"area::[api,web]":            "area::[api, web]",
			"  area :: [ api , web ] ":   "area::[api, web]",
			"area::![api, web]":          "area::![api, web]",
			"area::*":                    "area::*",
			"area::!*":                   "area::!*",
			"a::x AND b::y Or c::z":      "a::x and b::y or c::z",
			"a::x and (b::y or c::z)":    "a::x and (b::y or c::z)",
			"(a::x and b::y) or c::z":    "a::x and b::y or c::z",
			"not a::x and b::y":          "not a::x and b::y",
			"not (a::x or b::y)":         "not (a::x or b::y)",
			"not not a::x":               "not not a::x",
			"((a::x))":                   "a::x",
			"not::x and and::y or or::z": "not::x and and::y or or::z",
			"état::déjà-vu":              "état::déjà-vu",
			"v1.2::rc_1":                 "v1.2::rc_1",
			"category1::!* and (category2::![v1, v2] or category3::[v3, v4])": "category1::!* and (category2::![v1, v2] or category3::[v3, v4])",
		} {
			expr, err := labels.Parse(in)
			require.NoError(t, err, in)
			assert.Equal(t, want, expr.String(), in)
			again, err := labels.Parse(expr.String())
			require.NoError(t, err, in)
			assert.Equal(t, expr, again, in)
		}
	})

	t.Run("not binds tightest, then and, then or", func(t *testing.T) {
		expr, err := labels.Parse("not a::x and b::y or c::z")
		require.NoError(t, err)
		require.Equal(t, labels.OpOr, expr.Op)
		require.Len(t, expr.Args, 2)
		and := expr.Args[0]
		require.Equal(t, labels.OpAnd, and.Op)
		assert.Equal(t, labels.OpNot, and.Args[0].Op)
		assert.Equal(
			t,
			&labels.Expr{Op: labels.OpTerm, Category: "c", Kind: labels.KindAny, Values: []string{"z"}},
			expr.Args[1],
		)
	})

	t.Run("terms", func(t *testing.T) {
		for in, want := range map[string]*labels.Expr{
			"a::x":       {Category: "a", Kind: labels.KindAny, Values: []string{"x"}},
			"a::[x, y]":  {Category: "a", Kind: labels.KindAny, Values: []string{"x", "y"}},
			"a::![x, y]": {Category: "a", Kind: labels.KindNone, Values: []string{"x", "y"}},
			"a::*":       {Category: "a", Kind: labels.KindSet},
			"a::!*":      {Category: "a", Kind: labels.KindUnset},
			"set::set":   {Category: "set", Kind: labels.KindAny, Values: []string{"set"}},
		} {
			expr, err := labels.Parse(in)
			require.NoError(t, err, in)
			assert.Equal(t, want, expr, in)
		}
	})

	t.Run("errors tell why and where", func(t *testing.T) {
		for in, want := range map[string]struct {
			err    error
			offset int
		}{
			"":                     {labels.ErrFilterEnd, 0},
			"a::":                  {labels.ErrFilterEnd, 3},
			"a::x and":             {labels.ErrFilterEnd, 8},
			"a::x b::y":            {labels.ErrFilterUnexpected, 5},
			"a:x":                  {labels.ErrFilterUnexpected, 1},
			"a::10:30":             {labels.ErrFilterUnexpected, 5},
			"a::\"x\"":             {labels.ErrFilterUnexpected, 3},
			"a::[]":                {labels.ErrFilterList, 4},
			"a::[x,]":              {labels.ErrFilterList, 6},
			"a::[x":                {labels.ErrFilterEnd, 5},
			"a::!x":                {labels.ErrFilterUnexpected, 4},
			"(a::x":                {labels.ErrFilterEnd, 5},
			"a::x)":                {labels.ErrFilterUnexpected, 4},
			"-a::x":                {labels.ErrFilterName, 0},
			"a::_x":                {labels.ErrFilterName, 3},
			"seventeen-letters::x": {labels.ErrFilterName, 0},
			"a::seventeen-letters": {labels.ErrFilterName, 3},
			"a::x or a::y and ::z": {labels.ErrFilterUnexpected, 13},
			"a::x and not":         {labels.ErrFilterEnd, 12},
		} {
			_, err := labels.Parse(in)
			require.Error(t, err, in)
			require.ErrorIs(t, err, labels.ErrInvalidFilter, in)
			require.ErrorIs(t, err, want.err, in)
			var syntax *labels.SyntaxError
			require.ErrorAs(t, err, &syntax, in)
			assert.Equal(t, want.offset, syntax.Offset, in)
		}
	})

	t.Run("limits", func(t *testing.T) {
		values := make([]string, 0, labels.MaxFilterValues+1)
		for range labels.MaxFilterValues + 1 {
			values = append(values, "v")
		}
		_, err := labels.Parse("a::[" + strings.Join(values, ",") + "]")
		require.ErrorIs(t, err, labels.ErrFilterList)
		_, err = labels.Parse("a::[" + strings.Join(values[1:], ",") + "]")
		require.NoError(t, err)

		_, err = labels.Parse("a::[" + strings.Join(values[1:], ",") + "] and a::*")
		require.ErrorIs(t, err, labels.ErrFilterTooComplex)

		_, err = labels.Parse(
			strings.Repeat("(", labels.MaxFilterDepth) + "a::x" + strings.Repeat(")", labels.MaxFilterDepth),
		)
		require.NoError(t, err)
		_, err = labels.Parse(
			strings.Repeat("(", labels.MaxFilterDepth+1) + "a::x" + strings.Repeat(")", labels.MaxFilterDepth+1),
		)
		require.ErrorIs(t, err, labels.ErrFilterTooDeep)

		_, err = labels.Parse(strings.Repeat(" ", labels.MaxFilterLength) + "a::x")
		require.ErrorIs(t, err, labels.ErrFilterTooLong)
	})
}

func Fuzz_Parse(f *testing.F) {
	for _, seed := range []string{
		"a::x", "a::[x, y] and not b::*", "(a::!* or b::![c]) and not::x", "a::x)", "é::ü", "a::[", "not not",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, in string) {
		expr, err := labels.Parse(in)
		if err != nil {
			require.ErrorIs(t, err, labels.ErrInvalidFilter)
			return
		}
		printed := expr.String()
		if utf8.RuneCountInString(printed) > labels.MaxFilterLength {
			// Spaces the input left out can make it longer.
			return
		}
		again, err := labels.Parse(printed)
		require.NoError(t, err, printed)
		require.Equal(t, printed, again.String())
	})
}
