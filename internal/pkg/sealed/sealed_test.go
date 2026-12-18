package sealed_test

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/sealed"
)

func TestSealOpen(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	s, err := sealed.Seal(key, []byte("secret"))
	require.NoError(t, err)
	assert.NotContains(t, s, "secret")

	plain, err := sealed.Open(key, s)
	require.NoError(t, err)
	assert.Equal(t, "secret", string(plain))

	_, err = sealed.Open(bytes.Repeat([]byte{8}, 32), s)
	require.ErrorIs(t, err, sealed.ErrCiphertext)
	_, err = sealed.Open(key, "not base64!")
	require.ErrorIs(t, err, sealed.ErrCiphertext)
}
