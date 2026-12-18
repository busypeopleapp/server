package repository_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
)

func TestLocale_MarshalJSON(t *testing.T) {
	data, err := json.Marshal(repository.LocaleEnUS)
	require.NoError(t, err)
	assert.Equal(t, `"en_US"`, string(data))
}

func TestLocale_UnmarshalJSON(t *testing.T) {
	t.Run("valid locale", func(t *testing.T) {
		var l repository.Locale
		err := json.Unmarshal([]byte(`"fr_FR"`), &l)
		require.NoError(t, err)
		assert.Equal(t, repository.LocaleFrFR, l)
	})

	t.Run("empty string defaults to en_US", func(t *testing.T) {
		var l repository.Locale
		err := json.Unmarshal([]byte(`""`), &l)
		require.NoError(t, err)
		assert.Equal(t, repository.LocaleEnUS, l)
	})

	t.Run("invalid locale returns error", func(t *testing.T) {
		var l repository.Locale
		err := json.Unmarshal([]byte(`"xx_XX"`), &l)
		require.Error(t, err)
		require.ErrorContains(t, err, "unsupported locale")
	})

	t.Run("invalid json returns error", func(t *testing.T) {
		var l repository.Locale
		err := json.Unmarshal([]byte(`not-json`), &l)
		require.Error(t, err)
	})
}
