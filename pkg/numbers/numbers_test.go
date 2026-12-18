package numbers_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/pkg/numbers"
)

func TestUnsigned(t *testing.T) {
	assert.Equal(t, uint64(42), numbers.Unsigned[uint64](int64(42)))
	assert.Equal(t, uint32(0), numbers.Unsigned[uint32](int32(-1)), "a negative value is 0, not a wrap around")
	assert.Equal(t, uint(7), numbers.Unsigned[uint](7))
}

func TestUnsignedPTR(t *testing.T) {
	assert.Nil(t, numbers.UnsignedPTR[uint32, int32](nil))
	v := int32(5)
	got := numbers.UnsignedPTR[uint32](&v)
	if assert.NotNil(t, got) {
		assert.Equal(t, uint32(5), *got)
	}
}
