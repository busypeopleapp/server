package settings_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/resources/settings"
	module "busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandleGetPublic(t *testing.T) {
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
