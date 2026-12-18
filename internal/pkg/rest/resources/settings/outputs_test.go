package settings_test

import (
	"encoding/base64"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resources/settings"
	module "busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/testhelpers"
)

func Test_settingToOutput(t *testing.T) {
	loc := i18n.DefaultLocale

	t.Run("non-sensitive setting", func(t *testing.T) {
		s := *testhelpers.NewTestSetting("domain", repository.SettingTypeString,
			testhelpers.WithCategory(module.Key("app")),
			testhelpers.WithTitle("Application Domain"),
			testhelpers.WithDescription("Application domain"),
			testhelpers.WithWarning("Changing this may break links"),
			testhelpers.WithValue("example.com"),
			testhelpers.WithDefault("busypeople.app"),
		)

		out := settings.SettingToOutput(s, false, loc)

		assert.Equal(t, "app.domain", out.Key)
		assert.Equal(t, "string", out.Type)
		assert.Equal(t, "busypeople.app", out.Default)
		assert.Equal(t, "Application Domain", out.Title)
		assert.Equal(t, "Application domain", out.Description)
		assert.Equal(t, "Changing this may break links", out.Warning)
		assert.False(t, out.Sensitive)
		assert.Equal(t, "example.com", out.Value)
		assert.Nil(t, out.LastEdited)
	})

	t.Run("sensitive setting hidden", func(t *testing.T) {
		s := *testhelpers.NewTestSetting("secret", repository.SettingTypeString,
			testhelpers.WithCategory(module.Key("api")),
			testhelpers.WithSensitive(),
			testhelpers.WithValue("super-secret-token"),
		)

		out := settings.SettingToOutput(s, false, loc)

		assert.True(t, out.Sensitive)
		assert.Equal(t, "**************", out.Value)
	})

	t.Run("sensitive setting revealed", func(t *testing.T) {
		s := *testhelpers.NewTestSetting("secret", repository.SettingTypeString,
			testhelpers.WithCategory(module.Key("api")),
			testhelpers.WithSensitive(),
			testhelpers.WithValue("super-secret-token"),
		)

		out := settings.SettingToOutput(s, true, loc)

		assert.True(t, out.Sensitive)
		assert.Equal(t, base64.RawURLEncoding.EncodeToString([]byte("super-secret-token")), out.Value)
	})

	t.Run("with last edited", func(t *testing.T) {
		edited := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
		s := *testhelpers.NewTestSetting("domain", repository.SettingTypeString,
			testhelpers.WithCategory(module.Key("app")),
			testhelpers.WithValue("example.com"),
			testhelpers.WithDefault("busypeople.app"),
			testhelpers.WithLastEdited(&edited),
		)

		out := settings.SettingToOutput(s, false, loc)
		assert.Equal(t, &edited, out.LastEdited)
	})

	t.Run("empty values", func(t *testing.T) {
		s := module.Setting{}

		out := settings.SettingToOutput(s, false, loc)

		assert.Equal(t, ".", out.Key)
		assert.Empty(t, out.Type)
		assert.Empty(t, out.Default)
		assert.Empty(t, out.Title)
		assert.Empty(t, out.Description)
		assert.Empty(t, out.Warning)
		assert.False(t, out.Sensitive)
		assert.Empty(t, out.Value)
		assert.Nil(t, out.LastEdited)
	})
}

func Test_settingToPublicOutput(t *testing.T) {
	t.Run("returns only key type and value", func(t *testing.T) {
		edited := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
		s := *testhelpers.NewTestSetting("domain", repository.SettingTypeString,
			testhelpers.WithCategory(module.Key("app")),
			testhelpers.WithDescription("Application domain"),
			testhelpers.WithWarning("Changing this may break links"),
			testhelpers.WithPublic(),
			testhelpers.WithValue("example.com"),
			testhelpers.WithDefault("busypeople.app"),
			testhelpers.WithLastEdited(&edited),
		)

		out := settings.SettingToPublicOutput(s)

		assert.Equal(t, "app.domain", out.Key)
		assert.Equal(t, "string", out.Type)
		assert.Equal(t, "example.com", out.Value)
	})

	t.Run("empty values", func(t *testing.T) {
		s := module.Setting{}

		out := settings.SettingToPublicOutput(s)

		assert.Equal(t, ".", out.Key)
		assert.Empty(t, out.Type)
		assert.Empty(t, out.Value)
	})
}

func TestCategoryCountOutput_Zero(t *testing.T) {
	// A category without matching settings counts 0: the output must still
	// pass the server's output validation, or the route answers 500.
	require.NoError(t, rest.Validator.Struct(settings.CategoryCountOutput{Key: "common"}))
}
