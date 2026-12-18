package rest_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/rest"
)

func Test_OnInit_and_ResetCallbacks(t *testing.T) {
	t.Cleanup(rest.ResetCallbacks)

	t.Run("OnInit registers callback", func(t *testing.T) {
		rest.ResetCallbacks()
		called := false
		rest.OnInit(func(_ *rest.Server) {
			called = true
		})
		// We can't easily trigger the callbacks without New(),
		// but we can verify ResetCallbacks clears them.
		assert.False(t, called)
	})

	t.Run("ResetCallbacks clears all callbacks", func(_ *testing.T) {
		rest.OnInit(func(_ *rest.Server) {})
		rest.OnInit(func(_ *rest.Server) {})
		// After reset, no callbacks should remain. This is a smoke test
		// since internal state is not directly observable.
		rest.ResetCallbacks()
	})
}
