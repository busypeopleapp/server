package settings_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/resources/settings"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	module "busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_handlePatch(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)

		existing := testhelpers.NewTestSetting("app.timeout", repository.SettingTypeDuration,
			testhelpers.WithTypedDefault(time.Second),
			testhelpers.WithValue("1000000000"),
			testhelpers.WithDefault("1000000000"),
		)

		updated := testhelpers.NewTestSetting("app.timeout", repository.SettingTypeDuration,
			testhelpers.WithTypedDefault(time.Second),
			testhelpers.WithValue("5000000000"),
			testhelpers.WithDefault("1000000000"),
		)

		m.settings.On("Inspect", t.Context(), module.Key("app"), module.Key("timeout")).
			Return(existing).Once()
		m.settings.On("Set", t.Context(), module.Key("app"), module.Key("timeout"), 5*time.Second).
			Return(nil).Once()
		m.settings.On("Inspect", t.Context(), module.Key("app"), module.Key("timeout")).
			Return(updated).Once()

		resp, err := r.HandlePatchKey(t.Context(), settings.InputPatchKey{
			Name:  "app.timeout",
			Value: "5000000000",
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(settings.SettingOutput)
		require.True(t, ok)
		assert.Equal(t, "5000000000", out.Value)
	})

	t.Run("happy path with string setting", func(t *testing.T) {
		r, m := getInstance(t)

		existing := testhelpers.NewTestSetting("app.domain", repository.SettingTypeString,
			testhelpers.WithTypedDefault("busypeople.app"),
			testhelpers.WithValue("busypeople.app"),
			testhelpers.WithDefault("busypeople.app"),
		)

		updated := testhelpers.NewTestSetting("app.domain", repository.SettingTypeString,
			testhelpers.WithTypedDefault("busypeople.app"),
			testhelpers.WithValue("example.com"),
			testhelpers.WithDefault("busypeople.app"),
		)

		m.settings.On("Inspect", t.Context(), module.Key("app"), module.Key("domain")).
			Return(existing).Once()
		m.settings.On("Set", t.Context(), module.Key("app"), module.Key("domain"), "example.com").
			Return(nil).Once()
		m.settings.On("Inspect", t.Context(), module.Key("app"), module.Key("domain")).
			Return(updated).Once()

		resp, err := r.HandlePatchKey(t.Context(), settings.InputPatchKey{
			Name:  "app.domain",
			Value: "example.com",
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(settings.SettingOutput)
		require.True(t, ok)
		assert.Equal(t, "example.com", out.Value)
	})

	t.Run("invalid key", func(t *testing.T) {
		r, _ := getInstance(t)

		_, err := r.HandlePatchKey(t.Context(), settings.InputPatchKey{
			Name:  "INVALID KEY",
			Value: "whatever",
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.BadRequest, restErr.Type)
	})

	t.Run("setting not found", func(t *testing.T) {
		r, m := getInstance(t)

		m.settings.On("Inspect", t.Context(), module.Key("unknown"), module.Key("key")).
			Return(nil).Once()

		_, err := r.HandlePatchKey(t.Context(), settings.InputPatchKey{
			Name:  "unknown.key",
			Value: "whatever",
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("invalid value for type", func(t *testing.T) {
		r, m := getInstance(t)

		existing := testhelpers.NewTestSetting("app.timeout", repository.SettingTypeDuration,
			testhelpers.WithTypedDefault(time.Second),
			testhelpers.WithValue("1000000000"),
			testhelpers.WithDefault("1000000000"),
		)

		m.settings.On("Inspect", t.Context(), module.Key("app"), module.Key("timeout")).
			Return(existing).Once()

		_, err := r.HandlePatchKey(t.Context(), settings.InputPatchKey{
			Name:  "app.timeout",
			Value: "not-a-number",
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})

	t.Run("set returns error", func(t *testing.T) {
		r, m := getInstance(t)

		existing := testhelpers.NewTestSetting("app.domain", repository.SettingTypeString,
			testhelpers.WithTypedDefault("busypeople.app"),
			testhelpers.WithValue("busypeople.app"),
			testhelpers.WithDefault("busypeople.app"),
		)

		m.settings.On("Inspect", t.Context(), module.Key("app"), module.Key("domain")).
			Return(existing).Once()
		m.settings.On("Set", t.Context(), module.Key("app"), module.Key("domain"), "new.com").
			Return(assert.AnError).Once()

		_, err := r.HandlePatchKey(t.Context(), settings.InputPatchKey{
			Name:  "app.domain",
			Value: "new.com",
		})
		require.ErrorIs(t, err, assert.AnError)
	})

	t.Run("not found after set", func(t *testing.T) {
		r, m := getInstance(t)

		existing := testhelpers.NewTestSetting("app.domain", repository.SettingTypeString,
			testhelpers.WithTypedDefault("busypeople.app"),
			testhelpers.WithValue("busypeople.app"),
			testhelpers.WithDefault("busypeople.app"),
		)

		m.settings.On("Inspect", t.Context(), module.Key("app"), module.Key("domain")).
			Return(existing).Once()
		m.settings.On("Set", t.Context(), module.Key("app"), module.Key("domain"), "new.com").
			Return(nil).Once()
		m.settings.On("Inspect", t.Context(), module.Key("app"), module.Key("domain")).
			Return(nil).Once()

		_, err := r.HandlePatchKey(t.Context(), settings.InputPatchKey{
			Name:  "app.domain",
			Value: "new.com",
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})
}
