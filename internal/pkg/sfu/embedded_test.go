package sfu_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/sfu"
)

func TestEmbeddedURL(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "wss://localapi.busypeople.app/sfu", sfu.EmbeddedURL("https://localapi.busypeople.app/"))
	assert.Equal(t, "ws://localhost:8000/sfu", sfu.EmbeddedURL("http://localhost:8000"))
}
