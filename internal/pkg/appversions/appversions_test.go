package appversions_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/appversions"
	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/settings"
	mocks "busypeople.tech/server/testhelpers/mocks/internals/appversions"
)

// getInstance returns the minimums over floors, with the settings set to
// values (by kind; the others empty).
func getInstance(
	t *testing.T,
	floors map[auth.ClientKind]string,
	values map[auth.ClientKind]string,
) *appversions.Instance {
	t.Helper()
	s := mocks.NewSettings(t)
	for kind, key := range appversions.Kinds {
		s.On("GetString", mock.Anything, appversions.SettingsCategory, key, true).Return(values[kind], nil).Maybe()
	}
	return appversions.New(mocks.NewBroker(t), s, floors, zap.NewNop())
}

func Test_Check(t *testing.T) {
	t.Run("without minimum, every version passes", func(t *testing.T) {
		i := getInstance(t, nil, nil)
		for _, header := range []string{"desktop/0.0.1", "cli/1.0.0", "android/0.1.0", "iphone/0.0.0", "ipad/2.0.0"} {
			_, refused := i.Check(t.Context(), header)
			assert.False(t, refused, header)
		}
		assert.Empty(t, i.MinVersions(t.Context()))
	})

	t.Run("below the minimum is refused with the kind and the minimum; at it and above pass", func(t *testing.T) {
		i := getInstance(t, nil, map[auth.ClientKind]string{auth.ClientKindDesktop: "v1.2.0"})
		refusal, refused := i.Check(t.Context(), "desktop/1.1.9")
		require.True(t, refused)
		assert.Equal(t, appversions.Refusal{Kind: auth.ClientKindDesktop, MinVersion: "1.2.0"}, refusal)
		for _, header := range []string{"desktop/1.2.0-rc.1", "Desktop/v0.9.0"} {
			_, refused = i.Check(t.Context(), header)
			assert.True(t, refused, header)
		}
		for _, header := range []string{"desktop/1.2.0", "desktop/v1.2.0", "desktop/1.2.1", "desktop/1.10.0", "desktop/2.0.0-rc.1", "desktop/1.2.0+build.7"} {
			_, refused = i.Check(t.Context(), header)
			assert.False(t, refused, header)
		}
		_, refused = i.Check(t.Context(), "cli/0.0.1")
		assert.False(t, refused, "another kind has no minimum")
	})

	t.Run("the floor wins over a lower setting, the setting over a lower floor", func(t *testing.T) {
		i := getInstance(t,
			map[auth.ClientKind]string{auth.ClientKindDesktop: "2.0.0", auth.ClientKindCli: "1.0.0"},
			map[auth.ClientKind]string{auth.ClientKindDesktop: "1.5.0", auth.ClientKindCli: "1.3.0"},
		)
		assert.Equal(t, map[auth.ClientKind]string{
			auth.ClientKindDesktop: "2.0.0",
			auth.ClientKindCli:     "1.3.0",
		}, i.MinVersions(t.Context()))
		refusal, refused := i.Check(t.Context(), "desktop/1.9.0")
		require.True(t, refused)
		assert.Equal(t, "2.0.0", refusal.MinVersion)
		refusal, refused = i.Check(t.Context(), "cli/1.2.0")
		require.True(t, refused)
		assert.Equal(t, "1.3.0", refusal.MinVersion)
	})

	t.Run("dev, no header, web, an unknown kind and an unreadable version are never refused", func(t *testing.T) {
		values := map[auth.ClientKind]string{}
		for kind := range appversions.Kinds {
			values[kind] = "99.0.0"
		}
		i := getInstance(t, nil, values)
		for _, header := range []string{"desktop/dev", "", "web/0.0.1", "toaster/0.0.1", "desktop/1.2", "desktop/abc", "desktop", "desktop/"} {
			_, refused := i.Check(t.Context(), header)
			assert.False(t, refused, "%q", header)
		}
	})

	t.Run("the minimums are cached until invalidated", func(t *testing.T) {
		s := mocks.NewSettings(t)
		desktop := s.On("GetString", mock.Anything, appversions.SettingsCategory, appversions.SettingDesktopMinVersion, true).
			Return("1.0.0", nil).
			Once()
		for kind, key := range appversions.Kinds {
			if kind != auth.ClientKindDesktop {
				s.On("GetString", mock.Anything, appversions.SettingsCategory, key, true).Return("", nil)
			}
		}
		i := appversions.New(mocks.NewBroker(t), s, nil, zap.NewNop())
		assert.Equal(t, "1.0.0", i.MinVersions(t.Context())[auth.ClientKindDesktop])
		assert.Equal(t, "1.0.0", i.MinVersions(t.Context())[auth.ClientKindDesktop], "read from the cache")

		desktop.Unset()
		s.On("GetString", mock.Anything, appversions.SettingsCategory, appversions.SettingDesktopMinVersion, true).
			Return("1.1.0", nil).Once()
		i.Invalidate()
		assert.Equal(t, "1.1.0", i.MinVersions(t.Context())[auth.ClientKindDesktop])
	})

	t.Run("a setting that cannot be read counts as none, and is read again", func(t *testing.T) {
		s := mocks.NewSettings(t)
		s.On("GetString", mock.Anything, appversions.SettingsCategory, appversions.SettingDesktopMinVersion, true).
			Return("", errors.New("down")).Once()
		s.On("GetString", mock.Anything, appversions.SettingsCategory, appversions.SettingDesktopMinVersion, true).
			Return("1.0.0", nil).Once()
		for kind, key := range appversions.Kinds {
			if kind != auth.ClientKindDesktop {
				s.On("GetString", mock.Anything, appversions.SettingsCategory, key, true).Return("", nil)
			}
		}
		i := appversions.New(
			mocks.NewBroker(t),
			s,
			map[auth.ClientKind]string{auth.ClientKindDesktop: "0.5.0"},
			zap.NewNop(),
		)
		assert.Equal(t, "0.5.0", i.MinVersions(t.Context())[auth.ClientKindDesktop], "the floor still holds")
		assert.Equal(t, "1.0.0", i.MinVersions(t.Context())[auth.ClientKindDesktop])
	})
}

func Test_Settings(t *testing.T) {
	for kind, key := range appversions.Kinds {
		specs, err := settings.GetSpecs(appversions.SettingsCategory, key)
		require.NoError(t, err, kind)
		assert.True(t, specs.Public, "%s: the apps read it before signing in", kind)
		assert.Empty(t, specs.Default, kind)
		for _, ok := range []string{"", "1.2.3", "v1.2.3", "0.0.0", "10.20.30"} {
			require.NoError(t, specs.Validator(t.Context(), nil, ok), "%s %q", kind, ok)
		}
		for _, bad := range []string{"1.2", "latest", "1.2.3-rc.1", "1.2.3+build", "v", " 1.2.3", "1.2.3.4", "dev"} {
			require.Error(t, specs.Validator(t.Context(), nil, bad), "%s %q", kind, bad)
		}
	}
	_, hasWeb := appversions.Kinds[auth.ClientKindWeb]
	assert.False(t, hasWeb, "the instance serves the web app itself")
}

func Test_Floors(t *testing.T) {
	for kind, floor := range appversions.Floors {
		_, hasSetting := appversions.Kinds[kind]
		assert.True(t, hasSetting, "%s has a floor but no minimum", kind)
		assert.True(t, appversions.ValidMinVersion(floor) && floor != "", "%s: floor %q is not a version", kind, floor)
	}
}

func Test_ParseVersion(t *testing.T) {
	v := func(s string) appversions.Version {
		t.Helper()
		out, ok := appversions.ParseVersion(s)
		require.True(t, ok, s)
		return out
	}
	assert.True(t, v("1.2.3").Less(v("1.2.4")))
	assert.True(t, v("1.9.9").Less(v("1.10.0")))
	assert.True(t, v("1.2.3-rc.1").Less(v("1.2.3")))
	assert.False(t, v("1.2.3").Less(v("1.2.3-rc.1")))
	assert.False(t, v("v1.2.3").Less(v("1.2.3")))
	assert.False(t, v("1.2.3+build").Less(v("1.2.3")))
	assert.Equal(t, "1.2.3", v("v1.2.3-rc.1+b").String())
	for _, bad := range []string{"", "dev", "1.2", "1.2.3.4", "1234567890.0.0", "x1.2.3"} {
		_, ok := appversions.ParseVersion(bad)
		assert.False(t, ok, bad)
	}
}
