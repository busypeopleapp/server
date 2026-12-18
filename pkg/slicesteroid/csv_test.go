package slicesteroid_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// stringer is a tiny fixture used to verify CSV accepts any
// `fmt.Stringer` rather than only types from this codebase.
type stringer string

func (s stringer) String() string { return string(s) }

func Test_CSV(t *testing.T) {
	t.Run("joins String() with comma+space", func(t *testing.T) {
		got := slicesteroid.CSV([]stringer{"a", "b", "c"})
		assert.Equal(t, "a, b, c", got)
	})

	t.Run("single element produces no separator", func(t *testing.T) {
		got := slicesteroid.CSV([]stringer{"only"})
		assert.Equal(t, "only", got)
	})

	t.Run("empty slice returns empty string", func(t *testing.T) {
		assert.Empty(t, slicesteroid.CSV([]stringer{}))
		assert.Empty(t, slicesteroid.CSV[stringer](nil))
	})

	t.Run("works with value-receiver Stringer types like IDV7", func(t *testing.T) {
		// `types.IDV7.String()` is declared on the value receiver, so
		// a `[]types.IDV7` satisfies `[]fmt.Stringer` directly without
		// needing pointers. This is the common project use case.
		ids := []types.IDV7{types.NewIDV7Random(), types.NewIDV7Random()}
		got := slicesteroid.CSV(ids)
		assert.Contains(t, got, ids[0].String())
		assert.Contains(t, got, ids[1].String())
		assert.Contains(t, got, ", ")
	})
}
