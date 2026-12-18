package healthsettings_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/health"
	"busypeople.tech/server/internal/pkg/health/healthsettings"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/storage"
	hsMocks "busypeople.tech/server/testhelpers/mocks/internals/health/healthsettings"
)

func TestModule_ProvidesEveryInterface(t *testing.T) {
	var got []any
	app := fx.New(
		fx.NopLogger,
		fx.Supply(zap.NewNop(), new(settings.Instance)),
		healthsettings.Module,
		fx.Invoke(func(
			i *healthsettings.Instance,
			h health.Settings,
			d db.HealthSettings,
			c cachestore.HealthSettings,
			b broker.HealthSettings,
			s storage.HealthSettings,
			m mailing.HealthSettings,
		) {
			got = []any{h, d, c, b, s, m}
			for _, v := range got {
				assert.Same(t, i, v)
			}
		}),
	)
	require.NoError(t, app.Err())
	assert.Len(t, got, 6)
}

func TestInstance_Getters(t *testing.T) {
	getters := map[settings.Key]func(*healthsettings.Instance, context.Context) time.Duration{
		healthsettings.SettingsTimeout:         (*healthsettings.Instance).Timeout,
		healthsettings.SettingsCacheTTL:        (*healthsettings.Instance).CacheTTL,
		healthsettings.SettingsDBPingTimeout:   (*healthsettings.Instance).DBPingTimeout,
		healthsettings.SettingsDBSlowPing:      (*healthsettings.Instance).DBSlowPing,
		healthsettings.SettingsCacheSlowPing:   (*healthsettings.Instance).CacheSlowPing,
		healthsettings.SettingsOutboxMaxAge:    (*healthsettings.Instance).OutboxMaxAge,
		healthsettings.SettingsStorageCacheTTL: (*healthsettings.Instance).StorageCacheTTL,
		healthsettings.SettingsMailsMaxAge:     (*healthsettings.Instance).MailsMaxAge,
	}
	for key, get := range getters {
		t.Run(string(key), func(t *testing.T) {
			specs, err := settings.GetSpecs(healthsettings.SettingsCategory, key)
			require.NoError(t, err)

			t.Run("read", func(t *testing.T) {
				s := hsMocks.NewSettings(t)
				s.EXPECT().
					GetDuration(mock.Anything, healthsettings.SettingsCategory, key).
					Return(42*time.Millisecond, nil)
				assert.Equal(t, 42*time.Millisecond, get(healthsettings.New(s, zap.NewNop()), t.Context()))
			})

			t.Run("unreadable, the default", func(t *testing.T) {
				s := hsMocks.NewSettings(t)
				s.EXPECT().GetDuration(mock.Anything, healthsettings.SettingsCategory, key).
					Return(0, errors.New("database is down"))
				assert.Equal(t, specs.Default, get(healthsettings.New(s, zap.NewNop()), t.Context()))
			})

			t.Run("the default is valid", func(t *testing.T) {
				require.NotNil(t, specs.Validator)
				assert.NoError(t, specs.Validator(t.Context(), nil, specs.Default))
			})
		})
	}
}

func TestInstance_DBBusyPool(t *testing.T) {
	s := hsMocks.NewSettings(t)
	s.EXPECT().GetUint8(mock.Anything, healthsettings.SettingsCategory, healthsettings.SettingsDBBusyPool).
		Return(uint8(90), nil).Once()
	s.EXPECT().GetUint8(mock.Anything, healthsettings.SettingsCategory, healthsettings.SettingsDBBusyPool).
		Return(0, errors.New("database is down")).Once()
	i := healthsettings.New(s, zap.NewNop())

	assert.InDelta(t, 0.9, i.DBBusyPool(t.Context()), 1e-9)
	assert.InDelta(t, 0.8, i.DBBusyPool(t.Context()), 1e-9, "the default")

	specs, err := settings.GetSpecs(healthsettings.SettingsCategory, healthsettings.SettingsDBBusyPool)
	require.NoError(t, err)
	for _, p := range []uint8{1, 80, 100} {
		require.NoError(t, specs.Validator(t.Context(), nil, p))
	}
	for _, p := range []any{uint8(0), uint8(101), 80} {
		require.Error(t, specs.Validator(t.Context(), nil, p))
	}
}

func TestValidators(t *testing.T) {
	tests := []struct {
		key     settings.Key
		valid   []time.Duration
		invalid []time.Duration
	}{
		{
			healthsettings.SettingsTimeout,
			[]time.Duration{100 * time.Millisecond, 30 * time.Second},
			[]time.Duration{0, 99 * time.Millisecond, 31 * time.Second},
		},
		{healthsettings.SettingsCacheTTL, []time.Duration{0, time.Minute}, []time.Duration{time.Minute + 1}},
		{
			healthsettings.SettingsDBPingTimeout,
			[]time.Duration{10 * time.Millisecond, 30 * time.Second},
			[]time.Duration{0, 31 * time.Second},
		},
		{
			healthsettings.SettingsDBSlowPing,
			[]time.Duration{time.Millisecond, 30 * time.Second},
			[]time.Duration{0, 31 * time.Second},
		},
		{
			healthsettings.SettingsCacheSlowPing,
			[]time.Duration{time.Millisecond, 30 * time.Second},
			[]time.Duration{0, 31 * time.Second},
		},
		{
			healthsettings.SettingsOutboxMaxAge,
			[]time.Duration{time.Second, 24 * time.Hour},
			[]time.Duration{0, 25 * time.Hour},
		},
		{healthsettings.SettingsStorageCacheTTL, []time.Duration{0, time.Hour}, []time.Duration{time.Hour + 1}},
		{
			healthsettings.SettingsMailsMaxAge,
			[]time.Duration{time.Second, 24 * time.Hour},
			[]time.Duration{0, 25 * time.Hour},
		},
	}
	for _, tt := range tests {
		t.Run(string(tt.key), func(t *testing.T) {
			specs, err := settings.GetSpecs(healthsettings.SettingsCategory, tt.key)
			require.NoError(t, err)
			for _, d := range tt.valid {
				require.NoError(t, specs.Validator(t.Context(), nil, d), d.String())
			}
			for _, d := range tt.invalid {
				require.Error(t, specs.Validator(t.Context(), nil, d), d.String())
			}
			assert.Error(t, specs.Validator(t.Context(), nil, "2s"))
		})
	}
}
