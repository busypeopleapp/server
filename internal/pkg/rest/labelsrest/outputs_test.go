package labelsrest_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/rest/labelsrest"
	"busypeople.tech/server/pkg/types"
)

func Test_WithCounts(t *testing.T) {
	category, high, low := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	out := labelsrest.LabelCategoriesOutput{
		List: []labelsrest.LabelCategoryOutput{labelsrest.CategoryWithValues(labels.Category{
			ID:   category,
			Name: "priority",
			Values: []labels.Value{
				{ID: high, Category: category, Name: "high"},
				{ID: low, Category: category, Name: "low"},
			},
		})},
	}
	counts := labels.NewCounts()
	counts.Add("value", high, 3)
	counts.Add("unset", category, 7)

	got := labelsrest.WithCounts(out, counts).List[0]
	require.NotNil(t, got.UnsetCount)
	assert.Equal(t, int64(7), *got.UnsetCount)
	require.NotNil(t, got.Values[0].Count)
	assert.Equal(t, int64(3), *got.Values[0].Count)
	require.NotNil(t, got.Values[1].Count, "a value no item has counts zero")
	assert.Equal(t, int64(0), *got.Values[1].Count)
}

func Test_Labels(t *testing.T) {
	category, high := types.NewIDV7Random(), types.NewIDV7Random()
	categories := []labels.Category{{ID: category, Name: "priority", Short: "P", Values: []labels.Value{
		{ID: high, Category: category, Name: "high"},
	}}}

	got := labelsrest.Labels([]labels.Label{
		{Category: category, Value: high}, {Category: types.NewIDV7Random(), Value: types.NewIDV7Random()},
	}, categories)
	require.Len(t, got, 1, "a label of no known category is left out")
	assert.Equal(t, high, got[0].ID)
	assert.Equal(t, "P", *got[0].Category.Short)
	assert.Nil(t, got[0].Value.Short)
	assert.Empty(t, got[0].Category.Values)
}
