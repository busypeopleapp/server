package ranks_test

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/pkg/ranks"
)

func TestBetween(t *testing.T) {
	for _, tc := range []struct{ before, after string }{
		{"", ""},
		{"", "1"},
		{"", "01"},
		{"V", ""},
		{"V", "W"},
		{"V", "V1"},
		{"00000001V", "00000002V"},
		{"zz", ""},
		{"", "00001"},
	} {
		got, err := ranks.Between(tc.before, tc.after)
		require.NoError(t, err, tc)
		assert.Greater(t, got, tc.before, tc)
		if tc.after != "" {
			assert.Less(t, got, tc.after, tc)
		}
		assert.NotEqual(t, byte('0'), got[len(got)-1], tc)
	}
}

func TestBetween_Invalid(t *testing.T) {
	for _, tc := range []struct{ before, after string }{
		{"B", "A"},
		{"A", "A"},
		{"A0", ""},
		{"a-b", ""},
	} {
		_, err := ranks.Between(tc.before, tc.after)
		require.ErrorIs(t, err, ranks.ErrInvalid, tc)
	}
}

func TestBetween_KeepsOrderWhenInsertingAnywhere(t *testing.T) {
	list := []string{}
	r := rand.New(rand.NewPCG(1, 2))
	for range 2000 {
		at := r.IntN(len(list) + 1)
		before, after := "", ""
		if at > 0 {
			before = list[at-1]
		}
		if at < len(list) {
			after = list[at]
		}
		rank, err := ranks.Between(before, after)
		require.NoError(t, err)
		list = slices.Insert(list, at, rank)
	}
	assert.True(t, slices.IsSorted(list))
	assert.Len(t, slices.Compact(slices.Clone(list)), len(list))
}
