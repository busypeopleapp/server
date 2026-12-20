package settings_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
)

func Test_Register_limits(t *testing.T) {
	register := func(p settings.RegisterParams) (settings.Key, error) {
		p.Category = testCategory
		p.Key = settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
		p.Title = "a title"
		return p.Key, settings.Register(p)
	}

	t.Run("bounds in their string form", func(t *testing.T) {
		key, err := register(settings.RegisterParams{
			Default: time.Minute, Min: time.Second, Max: time.Hour,
		})
		require.NoError(t, err)
		specs, err := settings.GetSpecs(testCategory, key)
		require.NoError(t, err)
		require.NotNil(t, specs.Lowest())
		require.NotNil(t, specs.Highest())
		assert.Equal(t, "1000000000", *specs.Lowest())
		assert.Equal(t, "3600000000000", *specs.Highest())
		assert.Nil(t, specs.Options())
	})

	t.Run("no bounds", func(t *testing.T) {
		key, err := register(settings.RegisterParams{Default: uint16(3), Min: uint16(1)})
		require.NoError(t, err)
		specs, err := settings.GetSpecs(testCategory, key)
		require.NoError(t, err)
		assert.Equal(t, "1", *specs.Lowest())
		assert.Nil(t, specs.Highest())
	})

	t.Run("values", func(t *testing.T) {
		key, err := register(settings.RegisterParams{
			Default: "b",
			Values:  []settings.Choice{{Value: "a", Label: "First"}, {Value: "b"}},
		})
		require.NoError(t, err)
		specs, err := settings.GetSpecs(testCategory, key)
		require.NoError(t, err)
		assert.Equal(t, []settings.Option{{Value: "a", Label: "First"}, {Value: "b"}}, specs.Options())
	})

	for name, p := range map[string]settings.RegisterParams{
		"min of another type":      {Default: time.Minute, Min: int64(1)},
		"max of an unordered type": {Default: "a", Max: "z"},
		"default below min":        {Default: int64(0), Min: int64(1)},
		"default above max":        {Default: int64(11), Max: int64(10)},
		"min above max":            {Default: int64(5), Min: int64(6), Max: int64(4)},
		"value of another type":    {Default: "a", Values: []settings.Choice{{Value: "a"}, {Value: 2}}},
		"default none of values":   {Default: "c", Values: []settings.Choice{{Value: "a"}, {Value: "b"}}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := register(p)
			require.ErrorIs(t, err, settings.ErrInvalidSpec)
		})
	}
}

func Test_Instance_Set_limits(t *testing.T) {
	i, _ := getInstance(t)
	bounded := settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
	chosen := settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
	require.NoError(t, settings.Register(
		settings.RegisterParams{
			Category: testCategory, Key: bounded, Title: "a title",
			Default: time.Minute, Min: time.Second, Max: time.Hour,
		},
		settings.RegisterParams{
			Category: testCategory, Key: chosen, Title: "a title",
			Default: "a", Values: []settings.Choice{{Value: "a"}, {Value: "b"}},
		},
	))

	for _, d := range []time.Duration{time.Millisecond, 2 * time.Hour} {
		err := i.Set(t.Context(), testCategory, bounded, d)
		require.ErrorIs(t, err, settings.ErrInvalidValue, d.String())
		require.ErrorIs(t, err, settings.ErrOutOfRange, d.String())
	}
	err := i.Set(t.Context(), testCategory, chosen, "c")
	require.ErrorIs(t, err, settings.ErrInvalidValue)
	require.ErrorIs(t, err, settings.ErrNotAChoice)
}
