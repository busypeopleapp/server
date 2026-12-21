package settings_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resources/settings"
	module "busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandleGetPublic(t *testing.T) {
	t.Run("tells the minimum app versions in force", func(t *testing.T) {
		r, m := getInstance(t)
		m.settings.On("Public", t.Context()).Return(map[module.Key][]*module.Setting{}, nil).Once()
		m.apps.ExpectedCalls = nil
		m.apps.On("MinVersions", t.Context()).
			Return(map[auth.ClientKind]string{auth.ClientKindDesktop: "1.2.0", auth.ClientKindCli: "0.3.0"}).Once()

		resp, err := r.HandleGetPublic(t.Context(), settings.InputGetPublic{})
		require.NoError(t, err)
		out, ok := resp.Response.(settings.PublicSettingsOutput)
		require.True(t, ok)
		assert.Equal(t, map[string]string{"desktop": "1.2.0", "cli": "0.3.0"}, out.AppMinVersions)
	})

	t.Run("without minimum, app_min_versions is empty, not null", func(t *testing.T) {
		r, m := getInstance(t)
		m.settings.On("Public", t.Context()).Return(map[module.Key][]*module.Setting{}, nil).Once()

		resp, err := r.HandleGetPublic(t.Context(), settings.InputGetPublic{})
		require.NoError(t, err)
		data, err := json.Marshal(resp.Response)
		require.NoError(t, err)
		assert.Contains(t, string(data), `"app_min_versions":{}`)
	})

	t.Run("an app too old for the instance still reads it", func(t *testing.T) {
		r, _ := getInstance(t)
		s := rest.New(nil, nil, nil, nil, nil, nil, nil, nil, rest.Config{}, zap.NewNop())
		r.RegisterGetPublicRoute(s)
		routes := s.Routes()
		require.Len(t, routes, 1)
		assert.True(t, routes[0].AnyAppVersion)
	})

	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)

		list := map[module.Key][]*module.Setting{
			"app": {
				testhelpers.NewTestSetting("domain", repository.SettingTypeString,
					testhelpers.WithCategory(module.Key("app")),
					testhelpers.WithDescription("Application domain"),
					testhelpers.WithPublic(),
					testhelpers.WithValue("example.com"),
					testhelpers.WithDefault("busypeople.app"),
				),
				testhelpers.NewTestSetting("name", repository.SettingTypeString,
					testhelpers.WithCategory(module.Key("app")),
					testhelpers.WithPublic(),
					testhelpers.WithValue("My App"),
					testhelpers.WithDefault("Community"),
				),
			},
		}

		m.settings.On("Public", t.Context()).
			Return(list, nil).Once()

		resp, err := r.HandleGetPublic(t.Context(), settings.InputGetPublic{})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(settings.PublicSettingsOutput)
		require.True(t, ok)
		assert.Len(t, out.List, 2)
		assert.True(t, out.RealtimeEnabled)
		assert.True(t, out.MailingEnabled)
		assert.True(t, out.PDFEnabled)
	})

	t.Run("empty results", func(t *testing.T) {
		r, m := getInstance(t)

		m.settings.On("Public", t.Context()).
			Return(map[module.Key][]*module.Setting{}, nil).Once()

		resp, err := r.HandleGetPublic(t.Context(), settings.InputGetPublic{})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(settings.PublicSettingsOutput)
		require.True(t, ok)
		assert.Empty(t, out.List)
	})

	t.Run("only exposes key type and value", func(t *testing.T) {
		r, m := getInstance(t)

		list := map[module.Key][]*module.Setting{
			"app": {
				testhelpers.NewTestSetting("domain", repository.SettingTypeString,
					testhelpers.WithCategory(module.Key("app")),
					testhelpers.WithDescription("Should not appear in output"),
					testhelpers.WithWarning("Should not appear in output"),
					testhelpers.WithPublic(),
					testhelpers.WithValue("example.com"),
					testhelpers.WithDefault("busypeople.app"),
				),
			},
		}

		m.settings.On("Public", t.Context()).
			Return(list, nil).Once()

		resp, err := r.HandleGetPublic(t.Context(), settings.InputGetPublic{})
		require.NoError(t, err)

		out, ok := resp.Response.(settings.PublicSettingsOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		assert.Equal(t, "app.domain", out.List[0].Key)
		assert.Equal(t, "string", out.List[0].Type)
		assert.Equal(t, "example.com", out.List[0].Value)
	})

	t.Run("public error", func(t *testing.T) {
		r, m := getInstance(t)

		m.settings.On("Public", t.Context()).
			Return(nil, assert.AnError).Once()

		_, err := r.HandleGetPublic(t.Context(), settings.InputGetPublic{})
		require.ErrorIs(t, err, assert.AnError)
	})
}
