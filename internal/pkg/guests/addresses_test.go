package guests_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/guests"
)

func TestCleanAddress(t *testing.T) {
	got, ok := guests.CleanAddress(" John.Smith+x@Example.com ")
	assert.True(t, ok)
	assert.Equal(t, "john.smith+x@example.com", got)
	for _, in := range []string{
		"", "john", "John <john@example.com>", "a@example.com, b@example.com", "a@example.com\r\nBcc: b@example.com",
		strings.Repeat("a", 250) + "@example.com",
	} {
		_, ok = guests.CleanAddress(in)
		assert.False(t, ok, in)
	}
}

func TestCleanAddresses(t *testing.T) {
	got, err := guests.CleanAddresses([]string{"Ann@example.com", "bob@example.com", "ann@example.com "})
	require.NoError(t, err)
	assert.Equal(t, []string{"ann@example.com", "bob@example.com"}, got)

	_, err = guests.CleanAddresses([]string{"ann@example.com", "bob", "cleo@"})
	var bad *guests.AddressesError
	require.ErrorAs(t, err, &bad)
	assert.Equal(t, []string{"bob", "cleo@"}, bad.Addresses)
}
