package slicesteroid_test

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/pkg/slicesteroid"
)

func Test_Map(t *testing.T) {
	t.Run("transforms elements", func(t *testing.T) {
		in := []int{1, 2, 3}
		out := slicesteroid.Map(in, func(v int) string {
			return strconv.Itoa(v * 2)
		})
		assert.Equal(t, []string{"2", "4", "6"}, out)
	})

	t.Run("empty slice returns empty slice", func(t *testing.T) {
		out := slicesteroid.Map([]int{}, func(v int) int { return v })
		assert.Empty(t, out)
		assert.NotNil(t, out)
	})

	t.Run("preserves order", func(t *testing.T) {
		in := []string{"c", "a", "b"}
		out := slicesteroid.Map(in, func(v string) string { return v + "!" })
		assert.Equal(t, []string{"c!", "a!", "b!"}, out)
	})

	t.Run("single element", func(t *testing.T) {
		out := slicesteroid.Map([]int{42}, func(v int) bool { return v > 0 })
		assert.Equal(t, []bool{true}, out)
	})
}
