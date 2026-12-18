package mailing_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"busypeople.tech/server/internal/pkg/settings"
)

func TestEnabled(t *testing.T) {
	t.Run("returns true when enabled", func(t *testing.T) {
		i, m := getInstance(t)
		m.settings.On("GetBool", t.Context(), mock.Anything, settings.Key("enabled")).
			Return(true, nil).Once()

		assert.True(t, i.Enabled(t.Context()))
	})

	t.Run("returns false when disabled", func(t *testing.T) {
		i, m := getInstance(t)
		m.settings.On("GetBool", t.Context(), mock.Anything, settings.Key("enabled")).
			Return(false, nil).Once()

		assert.False(t, i.Enabled(t.Context()))
	})

	t.Run("returns false on settings error", func(t *testing.T) {
		i, m := getInstance(t)
		m.settings.On("GetBool", t.Context(), mock.Anything, settings.Key("enabled")).
			Return(false, errors.New("db error")).Once()

		assert.False(t, i.Enabled(t.Context()))
	})
}
