package workspaces_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/signin"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandlePatchSettings_SignInMethods(t *testing.T) {
	wsID, adminID := types.NewIDV7Random(), types.NewIDV7Random()
	input := func(t *testing.T, key workspacesettings.Key, value string) workspaces.PatchSettingsInput {
		var in workspaces.PatchSettingsInput
		in.Settings = map[string]*string{string(key): new(value)}
		in.WorkspaceID = wsID
		in.User = testhelpers.GetTestUser(t, adminID)
		return in
	}
	google := signin.WorkspaceMethod(signin.ProviderGoogle)

	t.Run("the password cannot be turned off", func(t *testing.T) {
		r, _ := getInstance(t)

		_, err := r.HandlePatchSettings(t.Context(), input(t, signin.WorkspacePassword, "false"))
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, resterrors.PasswordOffRefused, restErr.Type)
	})

	t.Run("the password can be turned off from a session of a usable identity provider", func(t *testing.T) {
		r, m := getInstance(t)
		in := input(t, signin.WorkspacePassword, "false")
		in.Session.Method = "oidc:" + types.NewIDV7Random().String()
		m.connections.EXPECT().MethodAllowed(mock.Anything, wsID, in.Session.Method).Return(true, nil).Once()
		m.wsSettings.EXPECT().Set(mock.Anything, wsID,
			[]workspacesettings.Change{{Key: signin.WorkspacePassword, Value: new("false")}}, &adminID).
			Return([]workspacesettings.Setting{}, nil).Once()

		_, err := r.HandlePatchSettings(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("not from a session of an identity provider that cannot sign in", func(t *testing.T) {
		r, m := getInstance(t)
		in := input(t, signin.WorkspacePassword, "false")
		in.Session.Method = "oidc:" + types.NewIDV7Random().String()
		m.connections.EXPECT().MethodAllowed(mock.Anything, wsID, in.Session.Method).Return(false, nil).Once()

		_, err := r.HandlePatchSettings(t.Context(), in)
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, resterrors.PasswordOffRefused, restErr.Type)
	})

	t.Run("a provider can be turned off", func(t *testing.T) {
		r, m := getInstance(t)
		m.wsSettings.EXPECT().Set(mock.Anything, wsID,
			[]workspacesettings.Change{{Key: google, Value: new("false")}}, &adminID).
			Return([]workspacesettings.Setting{}, nil).Once()

		_, err := r.HandlePatchSettings(t.Context(), input(t, google, "false"))
		require.NoError(t, err)
	})

	t.Run("a provider the instance turned off cannot be turned on", func(t *testing.T) {
		r, m := getInstance(t)
		m.wsSettings.EXPECT().Set(mock.Anything, wsID,
			[]workspacesettings.Change{{Key: google, Value: new("true")}}, &adminID).
			Return(nil, &workspacesettings.SettingError{Key: google, Err: workspacesettings.ErrOffOnInstance}).Once()

		_, err := r.HandlePatchSettings(t.Context(), input(t, google, "true"))
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		assert.Contains(t, restErr.Fields, "settings."+string(google))
	})
}
