package settings_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest/resources/settings"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	module "busypeople.tech/server/internal/pkg/settings"
)

func Test_limits(t *testing.T) {
	const category = module.Key("restlimits")
	require.NoError(t, module.RegisterCategory(module.CategoryRegisterParams{Key: category, Title: "Limits"}))
	t.Cleanup(func() { module.UnregisterCategory(category) })
	require.NoError(t, module.Register(
		module.RegisterParams{
			Category: category, Key: "bounded", Title: "Bounded",
			Default: time.Minute, Min: time.Second, Max: time.Hour,
		},
		module.RegisterParams{
			Category: category, Key: "floor", Title: "Floor",
			Default: uint16(3), Min: uint16(1),
		},
		module.RegisterParams{
			Category: category, Key: "chosen", Title: "Chosen",
			Default: "a", Values: []module.Choice{{Value: "a", Label: "First"}, {Value: "b"}},
		},
	))
	setting := func(key module.Key) *module.Setting {
		specs, err := module.GetSpecs(category, key)
		require.NoError(t, err)
		return &module.Setting{Specs: *specs}
	}

	t.Run("output", func(t *testing.T) {
		out := settings.SettingToOutput(*setting("bounded"), false, i18n.DefaultLocale)
		require.NotNil(t, out.Min)
		require.NotNil(t, out.Max)
		assert.Equal(t, "1000000000", *out.Min)
		assert.Equal(t, "3600000000000", *out.Max)
		assert.Nil(t, out.Values)

		out = settings.SettingToOutput(*setting("chosen"), false, i18n.DefaultLocale)
		assert.Nil(t, out.Min)
		assert.Equal(t, []settings.SettingValueOutput{{Value: "a", Label: "First"}, {Value: "b"}}, out.Values)
	})

	for _, tt := range []struct {
		key     module.Key
		value   string
		typed   any
		err     error
		message string
	}{
		{"bounded", "1", time.Duration(1), module.ErrOutOfRange, "value must be from 1s to 1h0m0s"},
		{"floor", "0", uint16(0), module.ErrOutOfRange, "value must be at least 1"},
		{"chosen", "c", "c", module.ErrNotAChoice, "value must be one of: a, b"},
	} {
		t.Run("refused "+string(tt.key), func(t *testing.T) {
			r, m := getInstance(t)
			m.settings.On("Inspect", t.Context(), category, tt.key).Return(setting(tt.key)).Once()
			m.settings.On("Set", t.Context(), category, tt.key, tt.typed).
				Return(fmt.Errorf("%w: %w", module.ErrInvalidValue, tt.err)).Once()

			_, err := r.HandlePatchKey(t.Context(), settings.InputPatchKey{
				Name:  string(category) + "." + string(tt.key),
				Value: tt.value,
			})
			var restErr *resterrors.Error
			require.ErrorAs(t, err, &restErr)
			assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
			assert.Equal(t, []string{tt.message}, restErr.Details)
		})
	}
}
