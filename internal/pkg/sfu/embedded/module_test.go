package embedded_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/sfu/embedded"
)

func TestURL(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "wss://localapi.busypeople.app/sfu", embedded.URL("https://localapi.busypeople.app/"))
	assert.Equal(t, "ws://localhost:8000/sfu", embedded.URL("http://localhost:8000"))
}
