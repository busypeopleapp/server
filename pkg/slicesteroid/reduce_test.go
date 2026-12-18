package slicesteroid_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/pkg/slicesteroid"
)

func Test_Reduce(t *testing.T) {
	t.Run("sum integers", func(t *testing.T) {
		out := slicesteroid.Reduce([]int{1, 2, 3, 4}, 0, func(acc, v int) int {
			return acc + v
		})
		assert.Equal(t, 10, out)
	})

	t.Run("concatenate strings", func(t *testing.T) {
		out := slicesteroid.Reduce([]string{"a", "b", "c"}, "", func(acc string, v string) string {
			return acc + v
		})
		assert.Equal(t, "abc", out)
	})

	t.Run("empty slice returns initial", func(t *testing.T) {
		out := slicesteroid.Reduce([]int{}, 42, func(acc, v int) int {
			return acc + v
		})
		assert.Equal(t, 42, out)
	})

	t.Run("single element", func(t *testing.T) {
		out := slicesteroid.Reduce([]int{5}, 10, func(acc, v int) int {
			return acc + v
		})
		assert.Equal(t, 15, out)
	})

	t.Run("different input and output types", func(t *testing.T) {
		out := slicesteroid.Reduce([]string{"hello", "world"}, 0, func(acc int, v string) int {
			return acc + len(v)
		})
		assert.Equal(t, 10, out)
	})
}
