package auth_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/auth"
)

func TestClientKind_Native(t *testing.T) {
	for _, kind := range auth.ClientKindValues() {
		switch kind {
		case auth.ClientKindWeb, auth.ClientKindUnknown:
			assert.False(t, kind.Native(), kind)
		default:
			assert.True(t, kind.Native(), kind)
		}
	}
}
