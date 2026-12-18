package settings_test

import (
	"encoding/base64"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/resources/settings"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	module "busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandleGetKey(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)

		setting := testhelpers.NewTestSetting("domain", repository.SettingTypeString,
			testhelpers.WithCategory(module.Key("app")),
			testhelpers.WithDescription("Application domain"),
			testhelpers.WithValue("example.com"),
			testhelpers.WithDefault("busypeople.app"),
		)

		m.settings.On("Inspect", t.Context(), module.Key("app"), module.Key("domain"), false).
			Return(setting).Once()

		resp, err := r.HandleGetKey(t.Context(), settings.InputGetKey{
			Name:      "app.domain",
			Sensitive: false,
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(settings.SettingOutput)
		require.True(t, ok)
		assert.Equal(t, "app.domain", out.Key)
		assert.Equal(t, "example.com", out.Value)
	})

	t.Run("with sensitive reveal", func(t *testing.T) {
		r, m := getInstance(t)

		setting := testhelpers.NewTestSetting("token", repository.SettingTypeString,
			testhelpers.WithCategory(module.Key("api")),
			testhelpers.WithSensitive(),
			testhelpers.WithValue("secret-value"),
		)

		m.settings.On("Inspect", t.Context(), module.Key("api"), module.Key("token"), true).
			Return(setting).Once()

		resp, err := r.HandleGetKey(t.Context(), settings.InputGetKey{
			Name:      "api.token",
			Sensitive: true,
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(settings.SettingOutput)
		require.True(t, ok)
		assert.Equal(t, base64.RawURLEncoding.EncodeToString([]byte("secret-value")), out.Value)
	})

	t.Run("sensitive hidden when not requested", func(t *testing.T) {
		r, m := getInstance(t)

		setting := testhelpers.NewTestSetting("token", repository.SettingTypeString,
			testhelpers.WithCategory(module.Key("api")),
			testhelpers.WithSensitive(),
			testhelpers.WithValue("secret-value"),
		)

		m.settings.On("Inspect", t.Context(), module.Key("api"), module.Key("token"), false).
			Return(setting).Once()

		resp, err := r.HandleGetKey(t.Context(), settings.InputGetKey{
			Name:      "api.token",
			Sensitive: false,
		})
		require.NoError(t, err)

		out, ok := resp.Response.(settings.SettingOutput)
		require.True(t, ok)
		assert.Equal(t, "**************", out.Value)
	})

	t.Run("invalid key", func(t *testing.T) {
		r, _ := getInstance(t)

		_, err := r.HandleGetKey(t.Context(), settings.InputGetKey{
			Name: "INVALID KEY",
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.BadRequest, restErr.Type)
	})

	t.Run("not found", func(t *testing.T) {
		r, m := getInstance(t)

		m.settings.On("Inspect", t.Context(), module.Key("unknown"), module.Key("key"), false).
			Return(nil).Once()

		_, err := r.HandleGetKey(t.Context(), settings.InputGetKey{
			Name: "unknown.key",
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})
}
