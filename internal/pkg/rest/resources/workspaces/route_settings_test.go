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

func Test_Resource_HandleGetSettings(t *testing.T) {
	wsID := types.NewIDV7Random()
	r, m := getInstance(t)
	minV, maxV := int64(3), int64(50)
	m.wsSettings.EXPECT().List(t.Context(), wsID).Return([]workspacesettings.Setting{
		{Key: "chats.group.max_members", Kind: workspacesettings.KindInt, Title: "Group size",
			Value: "10", Default: "10", Min: &minV, Max: &maxV, Available: true, PlanMax: new(int64(50))},
		{Key: "calendars.enabled", Kind: workspacesettings.KindBool, Title: "Calendars",
			Value: "false", Default: "true", Feature: "calendars"},
	}, nil).Once()
	m.ws.On("IsAdmin", mock.Anything, wsID, types.IDV7{}).Return(false, nil).Once()

	var in workspaces.GetSettingsInput
	in.WorkspaceID = wsID
	resp, err := r.HandleGetSettings(t.Context(), in)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	out, ok := resp.Response.(workspaces.WorkspaceSettingsOutput)
	require.True(t, ok)
	require.Len(t, out.List, 2)
	assert.Equal(t, "10", out.List[0].Value)
	assert.Equal(t, int64(50), *out.List[0].Max)
	assert.True(t, out.List[0].Available)
	assert.Equal(t, uint64(50), *out.List[0].PlanMax)
	assert.Empty(t, out.List[0].Feature)
	assert.False(t, out.List[1].Available)
	assert.Equal(t, "calendars", out.List[1].Feature)
	assert.Nil(t, out.List[1].PlanMax)
}

func Test_Resource_HandlePatchSettings(t *testing.T) {
	wsID, admin := types.NewIDV7Random(), types.NewIDV7Random()
	input := func(t *testing.T, settings map[string]*string) workspaces.PatchSettingsInput {
		var in workspaces.PatchSettingsInput
		in.Settings = settings
		in.WorkspaceID = wsID
		in.User = testhelpers.GetTestUser(t, admin)
		return in
	}

	t.Run("changes are forwarded in key order with the actor", func(t *testing.T) {
		r, m := getInstance(t)
		m.wsSettings.EXPECT().Set(t.Context(), wsID, []workspacesettings.Change{
			{Key: "a.one", Value: new("1")},
			{Key: "b.two", Value: nil},
		}, mock.MatchedBy(func(a *types.IDV7) bool { return *a == admin })).
			Return([]workspacesettings.Setting{}, nil).Once()

		resp, err := r.HandlePatchSettings(t.Context(), input(t, map[string]*string{"b.two": nil, "a.one": new("1")}))
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("an invalid value is a 400 on that setting", func(t *testing.T) {
		r, m := getInstance(t)
		m.wsSettings.EXPECT().Set(t.Context(), wsID, mock.Anything, mock.Anything).
			Return(nil, &workspacesettings.SettingError{Key: "a.one", Err: workspacesettings.ErrInvalidValue}).Once()

		_, err := r.HandlePatchSettings(t.Context(), input(t, map[string]*string{"a.one": new("999")}))
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})

	t.Run("a value the plan does not allow is a 403", func(t *testing.T) {
		r, m := getInstance(t)
		m.wsSettings.EXPECT().Set(t.Context(), wsID, mock.Anything, mock.Anything).
			Return(nil, &workspacesettings.SettingError{Key: "a.one", Err: workspacesettings.ErrNotInPlan}).Once()

		_, err := r.HandlePatchSettings(t.Context(), input(t, map[string]*string{"a.one": new("true")}))
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, resterrors.PlanLimit, restErr.Type)
	})
}

func Test_Resource_HandleGetSettings_InstanceContact(t *testing.T) {
	wsID, userID := types.NewIDV7Random(), types.NewIDV7Random()
	contact := func(t *testing.T, admin bool, value string) string {
		t.Helper()
		r, m := getInstance(t)
		m.wsSettings.EXPECT().List(t.Context(), wsID).Return(nil, nil).Once()
		m.ws.On("IsAdmin", mock.Anything, wsID, userID).Return(admin, nil).Once()
		if admin {
			m.instance.On("GetString", mock.Anything, settings.CommonCategory, settings.CommonAdminContact).
				Return(value, nil).Once()
		}
		in := workspaces.GetSettingsInput{WorkspaceID: wsID}
		in.Session.User = userID
		resp, err := r.HandleGetSettings(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(workspaces.WorkspaceSettingsOutput)
		require.True(t, ok)
		return out.InstanceContact
	}

	t.Run("workspace admins get it", func(t *testing.T) {
		assert.Equal(t, "admin@example.com", contact(t, true, " admin@example.com\n"))
	})
	t.Run("empty when the instance gives none", func(t *testing.T) {
		assert.Empty(t, contact(t, true, ""))
	})
	t.Run("other members never get it", func(t *testing.T) {
		assert.Empty(t, contact(t, false, ""))
	})
}

func init() {
	if err := workspacesettings.RegisterCategory(
		workspacesettings.CategoryInfo{Key: "rest_shown", Title: "Shown", Description: "Listed"},
		workspacesettings.CategoryInfo{Key: "rest_hidden", Title: "Hidden"},
	); err != nil {
		panic(err)
	}
}

func Test_Resource_HandleGetSettings_Categories(t *testing.T) {
	wsID := types.NewIDV7Random()
	r, m := getInstance(t)
	m.wsSettings.EXPECT().List(t.Context(), wsID).Return([]workspacesettings.Setting{
		{Key: "rest_shown.flag", Kind: workspacesettings.KindBool, Title: "Flag", Value: "true", Default: "true",
			Category: "rest_shown", Available: true},
	}, nil).Once()
	m.ws.On("IsAdmin", mock.Anything, wsID, types.IDV7{}).Return(false, nil).Once()

	var in workspaces.GetSettingsInput
	in.WorkspaceID = wsID
	resp, err := r.HandleGetSettings(t.Context(), in)
	require.NoError(t, err)
	out, ok := resp.Response.(workspaces.WorkspaceSettingsOutput)
	require.True(t, ok)
	assert.Equal(t, "rest_shown", out.List[0].Category)
	assert.Equal(t, []workspaces.SettingCategoryOutput{{Key: "rest_shown", Title: "Shown", Description: "Listed"}},
		out.Categories, "only the categories of the listed settings")
}
