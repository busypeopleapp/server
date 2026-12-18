package workspaces_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandlePatchSettings_MFARequired(t *testing.T) {
	wsID, adminID := types.NewIDV7Random(), types.NewIDV7Random()
	input := func(t *testing.T, value string) workspaces.PatchSettingsInput {
		var in workspaces.PatchSettingsInput
		in.Settings = map[string]*string{string(mfa.WorkspaceRequired): new(value)}
		in.WorkspaceID = wsID
		in.User = testhelpers.GetTestUser(t, adminID)
		return in
	}
	changes := func(value string) []workspacesettings.Change {
		return []workspacesettings.Change{{Key: mfa.WorkspaceRequired, Value: new(value)}}
	}

	t.Run("an admin without a second factor cannot require one", func(t *testing.T) {
		r, m := getInstance(t)
		m.mfa.On("HasFactor", mock.Anything, adminID).Return(false, nil).Once()

		_, err := r.HandlePatchSettings(t.Context(), input(t, "true"))
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		require.Equal(t, resterrors.MfaNotSetUp, restErr.Type)
	})

	t.Run("an admin with one can", func(t *testing.T) {
		r, m := getInstance(t)
		m.mfa.On("HasFactor", mock.Anything, adminID).Return(true, nil).Once()
		m.wsSettings.EXPECT().Set(mock.Anything, wsID, changes("true"), &adminID).
			Return([]workspacesettings.Setting{}, nil).Once()

		_, err := r.HandlePatchSettings(t.Context(), input(t, "true"))
		require.NoError(t, err)
	})

	t.Run("turning the requirement off needs no factor", func(t *testing.T) {
		r, m := getInstance(t)
		m.wsSettings.EXPECT().Set(mock.Anything, wsID, changes("false"), &adminID).
			Return([]workspacesettings.Setting{}, nil).Once()

		_, err := r.HandlePatchSettings(t.Context(), input(t, "false"))
		require.NoError(t, err)
	})
}
