package settings_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/settings"
)

func Test_ValidatorStringNotEmpty(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		require.NoError(t, settings.ValidatorStringNotEmpty(t.Context(), "hello"))
		require.NoError(t, settings.ValidatorStringNotEmpty(t.Context(), " "))
	})

	t.Run("empty", func(t *testing.T) {
		err := settings.ValidatorStringNotEmpty(t.Context(), "")
		require.Error(t, err)
		require.ErrorIs(t, err, settings.ErrInvalidValue)
		require.ErrorContains(t, err, "cannot be empty")
	})
}

func Test_ValidatorStringNotOnlySpaces(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		require.NoError(t, settings.ValidatorStringNotOnlySpaces(t.Context(), "hello"))
	})

	t.Run("empty", func(t *testing.T) {
		err := settings.ValidatorStringNotOnlySpaces(t.Context(), "   ")
		require.Error(t, err)
		require.ErrorIs(t, err, settings.ErrInvalidValue)
		require.ErrorContains(t, err, "cannot be empty or only spaces")
	})
}
