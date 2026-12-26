package workhours_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_LocationOr(t *testing.T) {
	ws := types.NewIDV7Random()
	for name, c := range map[string]struct {
		zone, fallback *string
		// workspace is the workspace's time zone, nil when never set.
		workspace *string
		want      string
	}{
		"the profile's first":              {new("Asia/Tokyo"), new("Europe/Paris"), new("America/New_York"), "Asia/Tokyo"},
		"else the workspace's":             {nil, new("Europe/Paris"), new("America/New_York"), "America/New_York"},
		"UTC chosen by the workspace":      {nil, new("Europe/Paris"), new("UTC"), "UTC"},
		"the fallback when never set":      {nil, new("Europe/Paris"), nil, "Europe/Paris"},
		"an unknown zone counts as none":   {new("Mars/Base"), new("Europe/Paris"), nil, "Europe/Paris"},
		"UTC without any":                  {nil, nil, nil, "UTC"},
		"UTC with an unknown fallback":     {nil, new("Mars/Base"), nil, "UTC"},
		"the workspace's without fallback": {new(""), nil, new("America/New_York"), "America/New_York"},
	} {
		t.Run(name, func(t *testing.T) {
			i, m := getInstance(t)
			stored := "UTC"
			if c.workspace != nil {
				stored = *c.workspace
			}
			m.workspaceSettings.On("Customized", mock.Anything, ws, workhours.WorkspaceTimeZone).
				Return(c.workspace != nil, nil).Maybe()
			m.workspaceSettings.On("String", mock.Anything, ws, workhours.WorkspaceTimeZone).
				Return(stored, nil).Maybe()
			loc, err := i.LocationOr(t.Context(), ws, c.zone, c.fallback)
			require.NoError(t, err)
			assert.Equal(t, c.want, loc.String())
		})
	}

	t.Run("a failure to read the setting is returned", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaceSettings.On("Customized", mock.Anything, ws, workhours.WorkspaceTimeZone).
			Return(false, assert.AnError).Once()
		_, err := i.LocationOr(t.Context(), ws, nil, new("Europe/Paris"))
		require.ErrorIs(t, err, assert.AnError)
	})
}

func TestWorkspaceTimeZone_KeepsUTC(t *testing.T) {
	i := workspacesettings.New(nil, nil, nil, nil, nil, nil, zap.NewNop())
	got, err := i.Preview(t.Context(), types.NewIDV7Random(), []workspacesettings.Change{
		{Key: workhours.WorkspaceTimeZone, Value: new("UTC")},
	})
	require.NoError(t, err)
	assert.Equal(t, new("UTC"), got[0].Value, "UTC chosen on purpose is stored, not a reset")
}
