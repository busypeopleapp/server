package i18n_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
)

func TestNewLocale(t *testing.T) {
	l, err := i18n.NewLocale(
		repository.Locale("zz_ZZ"),
		"test",
		"test",
		"❓",
		2,
		"n>1",
		"short",
		"short",
		"long",
		"long",
	)
	assert.Nil(t, l, "should not return a locale")
	require.ErrorIs(t, err, i18n.ErrNoSuchLocale, "should return ErrNoSuchLocale")

	l, err = i18n.NewLocale(repository.LocaleFrFR, "test", "test", "❓", 2, "hello", "short", "short", "long", "long")
	assert.Nil(t, l, "should not return a locale")
	require.ErrorContains(t, err, "invalid plural definition", "should return the expected error message")
}

func TestGet(t *testing.T) {
	for _, l := range repository.AllLocaleValues() {
		t.Run(fmt.Sprintf("locale %s", l), func(t *testing.T) {
			loc, err := i18n.Get(l)
			require.NoError(t, err, "locale should exist: %s", l)
			require.NotNil(t, loc, "locale should be loaded: %s", l)
			assert.Equal(t, l, loc.Code(), "locale should match: %s", l)
		})
	}
	t.Run("unknown locale", func(t *testing.T) {
		loc, err := i18n.Get(repository.Locale("zz_ZZ"))
		assert.Nil(t, loc, "unknown locale should return nil")
		require.ErrorIs(t, err, i18n.ErrNoSuchLocale, "unknown locale should return ErrNoSuchLocale")
	})
}

func TestAll(t *testing.T) {
	all := repository.AllLocaleValues()
	got := i18n.All()
	assert.Len(t, got, len(all), "All() should return all locales")
	for _, l := range got {
		assert.Contains(t, all, l.Code(), "All() returns %s which is not defined", l.Code())
	}
}

func TestLocaleAccessors(t *testing.T) {
	loc, err := i18n.Get(repository.LocaleEnUS)
	require.NoError(t, err)

	assert.Equal(t, repository.LocaleEnUS, loc.Code())
	assert.Equal(t, "en", loc.Language())
	assert.Equal(t, "US", loc.Country())
	assert.NotEmpty(t, loc.Flag())
	assert.Equal(t, "English (United States)", loc.Name())
	assert.Equal(t, "English (United States)", loc.LocalizedName())
	assert.Equal(t, uint8(2), loc.PluralForms())
	assert.Equal(t, "n!=1", loc.PluralDefinition())
	assert.NotEmpty(t, loc.ShortDate())
	assert.NotEmpty(t, loc.ShortDateTime())
	assert.NotEmpty(t, loc.LongDate())
	assert.NotEmpty(t, loc.LongDateTime())
}

func TestDefaultLocale(t *testing.T) {
	assert.NotNil(t, i18n.DefaultLocale, "DefaultLocale should be set")
	assert.Equal(t, repository.LocaleEnUS, i18n.DefaultLocale.Code(), "DefaultLocale should be en_US")
}
