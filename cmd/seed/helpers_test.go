package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/pkg/types"
)

func Test_slugify(t *testing.T) {
	t.Run("simple name", func(t *testing.T) {
		got := slugify("Acme Corp", 0)
		assert.Equal(t, "acme-corp-0", got)
	})

	t.Run("unicode name", func(t *testing.T) {
		got := slugify("影師 Studio", 5)
		assert.Equal(t, "ying-shi-studio-5", got)
	})

	t.Run("long name truncated", func(t *testing.T) {
		long := "This Is A Very Long Company Name That Exceeds The Fifty Five Character Limit Easily"
		got := slugify(long, 1)
		// slug without suffix must be <= 55, total with "-1" <= 57
		assert.LessOrEqual(t, len(got), 58)
		assert.Contains(t, got, "-1")
	})
}

func Test_pickMembershipCount(t *testing.T) {
	t.Run("respects max workspaces", func(t *testing.T) {
		for range 100 {
			got := pickMembershipCount(1)
			assert.LessOrEqual(t, got, 1)
		}
	})

	t.Run("returns zero sometimes", func(t *testing.T) {
		zeros := 0
		for range 1000 {
			if pickMembershipCount(10) == 0 {
				zeros++
			}
		}
		assert.Positive(t, zeros, "should return 0 at least once in 1000 tries")
	})

	t.Run("returns multiple sometimes", func(t *testing.T) {
		multiples := 0
		for range 1000 {
			if pickMembershipCount(10) > 1 {
				multiples++
			}
		}
		assert.Positive(t, multiples, "should return >1 at least once in 1000 tries")
	})
}

func Test_pickRandom(t *testing.T) {
	ids := make([]types.IDV7, 5)
	for i := range ids {
		ids[i] = types.NewIDV7Random()
	}

	t.Run("returns requested count", func(t *testing.T) {
		got := pickRandom(ids, 3)
		assert.Len(t, got, 3)
	})

	t.Run("returns all when n >= len", func(t *testing.T) {
		got := pickRandom(ids, 10)
		assert.Len(t, got, 5)
	})

	t.Run("returns empty for zero", func(t *testing.T) {
		got := pickRandom(ids, 0)
		assert.Empty(t, got)
	})

	t.Run("does not modify original slice", func(t *testing.T) {
		original := make([]types.IDV7, len(ids))
		copy(original, ids)
		pickRandom(ids, 3)
		assert.Equal(t, original, ids)
	})

	t.Run("returns unique elements", func(t *testing.T) {
		got := pickRandom(ids, 4)
		seen := map[types.IDV7]bool{}
		for _, id := range got {
			require.False(t, seen[id], "duplicate id found")
			seen[id] = true
		}
	})
}
