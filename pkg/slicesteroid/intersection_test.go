package slicesteroid_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/pkg/slicesteroid"
)

func Test_Intersection(t *testing.T) {
	t.Run("returns elements in both", func(t *testing.T) {
		got := slicesteroid.Intersection([]int{1, 2, 3, 4}, []int{2, 4, 6})
		assert.Equal(t, []int{2, 4}, got)
	})

	t.Run("preserves order from first slice", func(t *testing.T) {
		// Order in `a` wins so callers can keep the "primary" list's
		// iteration order intact.
		got := slicesteroid.Intersection([]string{"b", "a", "c"}, []string{"a", "c", "b"})
		assert.Equal(t, []string{"b", "a", "c"}, got)
	})

	t.Run("dedupes on the first-slice side", func(t *testing.T) {
		got := slicesteroid.Intersection([]int{1, 1, 2, 2, 3}, []int{1, 2})
		assert.Equal(t, []int{1, 2}, got)
	})

	t.Run("nil for empty first slice", func(t *testing.T) {
		assert.Nil(t, slicesteroid.Intersection([]int{}, []int{1, 2}))
	})

	t.Run("nil for empty second slice", func(t *testing.T) {
		assert.Nil(t, slicesteroid.Intersection([]int{1, 2}, []int{}))
	})

	t.Run("nil when no overlap", func(t *testing.T) {
		assert.Nil(t, slicesteroid.Intersection([]int{1, 2}, []int{3, 4}))
	})
}
