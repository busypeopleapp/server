package workspaces_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_HandleGetSettings_Values(t *testing.T) {
	wsID, userID := types.NewIDV7Random(), types.NewIDV7Random()
	r, m := getInstance(t)
	m.wsSettings.EXPECT().List(t.Context(), wsID).Return([]workspacesettings.Setting{{
		Key:       workspacesettings.DefaultLocale,
		Kind:      workspacesettings.KindString,
		Title:     "Default language",
		Value:     "en_US",
		Category:  workspacesettings.GeneralCategory,
		Available: true,
		Values: []settings.Option{
			{Value: "en_US", Label: "English (United States)"},
			{Value: "fr_FR"},
		},
	}}, nil).Once()
	m.ws.On("IsAdmin", mock.Anything, wsID, userID).Return(false, nil).Once()

	in := workspaces.GetSettingsInput{WorkspaceID: wsID}
	in.Session.User = userID
	resp, err := r.HandleGetSettings(t.Context(), in)
	require.NoError(t, err)
	out, ok := resp.Response.(workspaces.WorkspaceSettingsOutput)
	require.True(t, ok)
	require.Len(t, out.List, 1)
	assert.Equal(t, []workspaces.WorkspaceSettingValueOutput{
		{Value: "en_US", Label: "English (United States)"},
		{Value: "fr_FR"},
	}, out.List[0].Values)
}
