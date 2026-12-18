package settings_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
)

func Test_Register(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		randKey := strings.ReplaceAll(types.NewIDV7Random().String(), "-", "")
		err := settings.Register(
			settings.RegisterParams{
				Category:    testCategory,
				Key:         settings.Key(randKey),
				Default:     time.Second,
				Title:       "a title",
				Description: "toto",
			},
		)
		require.NoError(t, err)
		assert.True(t, settings.IsRegistered(testCategory, settings.Key(randKey)))
	})

	t.Run("already registered", func(t *testing.T) {
		randKey := strings.ReplaceAll(types.NewIDV7Random().String(), "-", "")
		err := settings.Register(
			settings.RegisterParams{
				Category:    testCategory,
				Key:         settings.Key(randKey),
				Default:     time.Second,
				Title:       "a title",
				Description: "toto",
			},
		)
		require.NoError(t, err)

		err = settings.Register(
			settings.RegisterParams{
				Category:    testCategory,
				Key:         settings.Key(randKey),
				Default:     time.Second,
				Title:       "a title",
				Description: "toto",
			},
		)
		require.ErrorIs(t, err, settings.ErrAlreadyRegistered)
		require.ErrorContains(t, err, randKey)
	})

	t.Run("bad key", func(t *testing.T) {
		err := settings.Register(
			settings.RegisterParams{
				Category:    testCategory,
				Key:         settings.Key("...."),
				Default:     assert.AnError,
				Title:       "a title",
				Description: "toto",
			},
		)
		require.ErrorIs(t, err, settings.ErrInvalidSpec)
		require.ErrorContains(t, err, "setting_key")
	})

	t.Run("missing title", func(t *testing.T) {
		randKey := strings.ReplaceAll(types.NewIDV7Random().String(), "-", "")
		err := settings.Register(
			settings.RegisterParams{
				Category: testCategory,
				Key:      settings.Key(randKey),
				Default:  "hello",
			},
		)
		require.ErrorIs(t, err, settings.ErrInvalidSpec)
		require.ErrorContains(t, err, "Title")
	})

	t.Run("sensitive and public", func(t *testing.T) {
		randKey := strings.ReplaceAll(types.NewIDV7Random().String(), "-", "")
		err := settings.Register(
			settings.RegisterParams{
				Category:  testCategory,
				Key:       settings.Key(randKey),
				Default:   "hello",
				Title:     "a title",
				Sensitive: true,
				Public:    true,
			},
		)
		require.ErrorIs(t, err, settings.ErrInvalidSpec)
	})

	t.Run("bad default value", func(t *testing.T) {
		randKey := strings.ReplaceAll(types.NewIDV7Random().String(), "-", "")
		err := settings.Register(
			settings.RegisterParams{
				Category:    testCategory,
				Key:         settings.Key(randKey),
				Default:     assert.AnError,
				Title:       "a title",
				Description: "toto",
			},
		)
		require.ErrorIs(t, err, settings.ErrUnhandledType)
		require.ErrorContains(t, err, "*errors.errorString")
		require.ErrorContains(t, err, randKey)
	})
}

func Test_Register_copies_all_specs(t *testing.T) {
	randKey := strings.ReplaceAll(types.NewIDV7Random().String(), "-", "")
	err := settings.Register(
		settings.RegisterParams{
			Category:    testCategory,
			Key:         settings.Key(randKey),
			Default:     "hello",
			Title:       "a title",
			Description: "a description",
			Warning:     "a warning",
			Public:      true,
			Validator: func(_ context.Context, _ *settings.Instance, _ any) error {
				return nil
			},
		},
	)
	require.NoError(t, err)

	specs, err := settings.GetSpecs(testCategory, settings.Key(randKey))
	require.NoError(t, err)
	require.NotNil(t, specs)

	assert.Equal(t, settings.Key(randKey), specs.Key)
	assert.Equal(t, "hello", specs.Default)
	assert.Equal(t, "a title", specs.Title)
	assert.Equal(t, "a description", specs.Description)
	assert.Equal(t, "a warning", specs.Warning)
	assert.True(t, specs.Public, "Public must be copied from RegisterParams")
	assert.False(t, specs.Sensitive)
	assert.NotNil(t, specs.Validator)
}

func Test_Register_copies_sensitive(t *testing.T) {
	randKey := strings.ReplaceAll(types.NewIDV7Random().String(), "-", "")
	err := settings.Register(
		settings.RegisterParams{
			Category:  testCategory,
			Key:       settings.Key(randKey),
			Default:   "secret",
			Title:     "a title",
			Sensitive: true,
		},
	)
	require.NoError(t, err)

	specs, err := settings.GetSpecs(testCategory, settings.Key(randKey))
	require.NoError(t, err)
	require.NotNil(t, specs)

	assert.True(t, specs.Sensitive, "Sensitive must be copied from RegisterParams")
	assert.False(t, specs.Public)
}

func Test_GetSpecs(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		randKey := strings.ReplaceAll(types.NewIDV7Random().String(), "-", "")
		err := settings.Register(
			settings.RegisterParams{
				Category:    testCategory,
				Key:         settings.Key(randKey),
				Default:     time.Second,
				Title:       "a title",
				Description: "toto",
			},
		)
		require.NoError(t, err)

		specs, err := settings.GetSpecs(testCategory, settings.Key(randKey))
		require.NoError(t, err)
		require.NotNil(t, specs)
		assert.Equal(t, settings.Key(randKey), specs.Key)
		assert.Equal(t, "toto", specs.Description)
		assert.Equal(t, time.Second, specs.Default)
	})

	t.Run("unknown key", func(t *testing.T) {
		specs, err := settings.GetSpecs(
			testCategory,
			settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", "")),
		)
		require.ErrorIs(t, err, settings.ErrUnknown)
		assert.Nil(t, specs)
	})
}
