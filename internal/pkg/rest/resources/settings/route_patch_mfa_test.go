package settings_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/resources/settings"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	module "busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandlePatchKey_MFARequiredForInstanceAdmins(t *testing.T) {
	const key = "auth.mfa_required_for_instance_admins"
	setting := func(value string) *module.Setting {
		return testhelpers.NewTestSetting(key, repository.SettingTypeBool,
			testhelpers.WithTypedDefault(false),
			testhelpers.WithValue(value),
			testhelpers.WithDefault("false"),
		)
	}
	input := func(t *testing.T, value string) settings.InputPatchKey {
		var admin auth.AuthenticatedInstanceAdmin
		admin.User = testhelpers.GetTestAdminUser(t)
		return settings.InputPatchKey{AuthenticatedInstanceAdmin: admin, Name: key, Value: value}
	}

	t.Run("an admin without a second factor cannot require one", func(t *testing.T) {
		r, m := getInstance(t)
		in := input(t, "true")
		m.settings.On("Inspect", mock.Anything, module.Key("auth"), module.Key("mfa_required_for_instance_admins")).
			Return(setting("false")).Once()
		m.mfa.On("HasFactor", mock.Anything, in.User.ID()).Return(false, nil).Once()

		_, err := r.HandlePatchKey(t.Context(), in)
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, resterrors.MfaNotSetUp, restErr.Type)
	})

	t.Run("an admin with one can", func(t *testing.T) {
		r, m := getInstance(t)
		in := input(t, "true")
		m.settings.On("Inspect", mock.Anything, module.Key("auth"), module.Key("mfa_required_for_instance_admins")).
			Return(setting("false")).Once()
		m.mfa.On("HasFactor", mock.Anything, in.User.ID()).Return(true, nil).Once()
		m.settings.On("Set", mock.Anything, module.Key("auth"), module.Key("mfa_required_for_instance_admins"), true).
			Return(nil).Once()
		m.settings.On("Inspect", mock.Anything, module.Key("auth"), module.Key("mfa_required_for_instance_admins")).
			Return(setting("true")).Once()

		_, err := r.HandlePatchKey(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("turning it off needs no factor", func(t *testing.T) {
		r, m := getInstance(t)
		in := input(t, "false")
		m.settings.On("Inspect", mock.Anything, module.Key("auth"), module.Key("mfa_required_for_instance_admins")).
			Return(setting("true")).Once()
		m.settings.On("Set", mock.Anything, module.Key("auth"), module.Key("mfa_required_for_instance_admins"), false).
			Return(nil).Once()
		m.settings.On("Inspect", mock.Anything, module.Key("auth"), module.Key("mfa_required_for_instance_admins")).
			Return(setting("false")).Once()

		_, err := r.HandlePatchKey(t.Context(), in)
		require.NoError(t, err)
	})
}
