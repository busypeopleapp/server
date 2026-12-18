package workspaces_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// domainsSetting is auth.allowed_email_domains with the value v.
func domainsSetting(v string) workspacesettings.Setting {
	return workspacesettings.Setting{
		Key:       workspacesettings.AllowedEmailDomains,
		Kind:      workspacesettings.KindString,
		Title:     "Allowed email domains",
		Value:     v,
		Category:  workspacesettings.AuthCategory,
		Format:    workspacesettings.FormatDomains,
		Available: true,
	}
}

func Test_Resource_HandleGetSettings_EmailDomains(t *testing.T) {
	wsID, userID := types.NewIDV7Random(), types.NewIDV7Random()
	get := func(t *testing.T, admin bool) workspaces.WorkspaceSettingOutput {
		t.Helper()
		r, m := getInstance(t)
		m.wsSettings.EXPECT().List(t.Context(), wsID).
			Return([]workspacesettings.Setting{domainsSetting("bar.com,example.com")}, nil).Once()
		m.ws.On("IsAdmin", mock.Anything, wsID, userID).Return(admin, nil).Once()
		if admin {
			m.instance.On("GetString", mock.Anything, settings.CommonCategory, settings.CommonAdminContact).
				Return("", nil).Once()
			m.ws.On("ExcludedMembersCount", mock.Anything, wsID, []string{"bar.com", "example.com"}).
				Return(int64(3), nil).Once()
		}
		in := workspaces.GetSettingsInput{WorkspaceID: wsID}
		in.Session.User = userID
		resp, err := r.HandleGetSettings(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(workspaces.WorkspaceSettingsOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		return out.List[0]
	}

	t.Run("admins get the format and the excluded members", func(t *testing.T) {
		s := get(t, true)
		assert.Equal(t, "domains", s.Format)
		require.NotNil(t, s.ExcludedMembers)
		assert.Equal(t, int64(3), *s.ExcludedMembers)
	})

	t.Run("other members get the format only", func(t *testing.T) {
		s := get(t, false)
		assert.Equal(t, "domains", s.Format)
		assert.Nil(t, s.ExcludedMembers)
	})
}

func Test_Resource_HandlePatchSettings_EmailDomains(t *testing.T) {
	wsID, adminID := types.NewIDV7Random(), types.NewIDV7Random()
	input := func(t *testing.T, value string, dryRun bool) workspaces.PatchSettingsInput {
		var in workspaces.PatchSettingsInput
		in.Settings = map[string]*string{string(workspacesettings.AllowedEmailDomains): new(value)}
		in.WorkspaceID = wsID
		in.User = testhelpers.GetTestUser(t, adminID) // foo@bar.com
		in.DryRun = dryRun
		return in
	}
	changes := func(value string) []workspacesettings.Change {
		return []workspacesettings.Change{{Key: workspacesettings.AllowedEmailDomains, Value: new(value)}}
	}

	t.Run("dry run returns the would-be values without saving", func(t *testing.T) {
		r, m := getInstance(t)
		m.wsSettings.EXPECT().Preview(t.Context(), wsID, changes(" Bar.com ")).
			Return(changes("bar.com"), nil).Once()
		m.wsSettings.EXPECT().List(t.Context(), wsID).
			Return([]workspacesettings.Setting{domainsSetting("")}, nil).Once()
		m.ws.On("ExcludedMembersCount", mock.Anything, wsID, []string{"bar.com"}).Return(int64(2), nil).Once()

		resp, err := r.HandlePatchSettings(t.Context(), input(t, " Bar.com ", true))
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		out, ok := resp.Response.(workspaces.WorkspaceSettingsOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		assert.Equal(t, "bar.com", out.List[0].Value)
		assert.True(t, out.List[0].Customized)
		require.NotNil(t, out.List[0].ExcludedMembers)
		assert.Equal(t, int64(2), *out.List[0].ExcludedMembers)
	})

	t.Run("dry run of a reset reads as the default", func(t *testing.T) {
		r, m := getInstance(t)
		reset := []workspacesettings.Change{{Key: workspacesettings.AllowedEmailDomains}}
		m.wsSettings.EXPECT().Preview(t.Context(), wsID, changes("")).Return(reset, nil).Once()
		m.wsSettings.EXPECT().List(t.Context(), wsID).
			Return([]workspacesettings.Setting{domainsSetting("bar.com")}, nil).Once()
		m.ws.On("ExcludedMembersCount", mock.Anything, wsID, []string(nil)).Return(int64(0), nil).Once()

		resp, err := r.HandlePatchSettings(t.Context(), input(t, "", true))
		require.NoError(t, err)
		out, ok := resp.Response.(workspaces.WorkspaceSettingsOutput)
		require.True(t, ok)
		assert.Empty(t, out.List[0].Value)
		assert.False(t, out.List[0].Customized)
	})

	t.Run("saving checks first, then saves", func(t *testing.T) {
		r, m := getInstance(t)
		m.wsSettings.EXPECT().Preview(t.Context(), wsID, changes("bar.com")).Return(changes("bar.com"), nil).Once()
		m.wsSettings.EXPECT().Set(t.Context(), wsID, changes("bar.com"), mock.Anything).
			Return([]workspacesettings.Setting{domainsSetting("bar.com")}, nil).Once()
		m.ws.On("ExcludedMembersCount", mock.Anything, wsID, []string{"bar.com"}).Return(int64(0), nil).Once()

		resp, err := r.HandlePatchSettings(t.Context(), input(t, "bar.com", false))
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	for _, dryRun := range []bool{false, true} {
		t.Run("domains excluding the admin are refused", func(t *testing.T) {
			r, m := getInstance(t)
			m.wsSettings.EXPECT().Preview(t.Context(), wsID, changes("example.com")).
				Return(changes("example.com"), nil).Once()

			_, err := r.HandlePatchSettings(t.Context(), input(t, "example.com", dryRun))
			restErr, ok := errors.AsType[*resterrors.Error](err)
			require.True(t, ok)
			assert.Equal(t, resterrors.SelfExcluded, restErr.Type)
		})
	}

	t.Run("an invalid domain is refused on that setting", func(t *testing.T) {
		r, m := getInstance(t)
		m.wsSettings.EXPECT().Preview(t.Context(), wsID, changes("not a domain")).
			Return(nil, &workspacesettings.SettingError{
				Key: workspacesettings.AllowedEmailDomains,
				Err: workspacesettings.ErrInvalidValue,
			}).Once()

		_, err := r.HandlePatchSettings(t.Context(), input(t, "not a domain", true))
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})
}
