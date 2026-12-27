package workspacesettings_test

import (
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_DisabledNameField(t *testing.T) {
	ws := types.NewIDV7Random()

	t.Run("used by default", func(t *testing.T) {
		i, m := getInstance(t)
		expectRows(t, m, pgxmock.NewRows(settingColumns))
		expectRows(t, m, pgxmock.NewRows(settingColumns))
		field, err := i.DisabledNameField(t.Context(), ws, new("Dr"), new("Juju"))
		require.NoError(t, err)
		assert.Empty(t, field)
	})

	t.Run("a nickname turned off is named; clearing or leaving it is not", func(t *testing.T) {
		i, m := getInstance(t)
		stored := func() *pgxmock.Rows {
			return pgxmock.NewRows(settingColumns).
				AddRow(ws, string(workspacesettings.UseNicknames), "false", time.Now(), types.NullIDV7{})
		}
		expectRows(t, m, stored()) // civility, on by default
		expectRows(t, m, stored())
		field, err := i.DisabledNameField(t.Context(), ws, new("Dr"), new("Juju"))
		require.NoError(t, err)
		assert.Equal(t, "nickname", field)

		field, err = i.DisabledNameField(t.Context(), ws, nil, new(" "))
		require.NoError(t, err)
		assert.Empty(t, field, "clearing reads no setting")
	})
}

func TestInstance_MemberLocale(t *testing.T) {
	ws := types.NewIDV7Random()
	for name, tc := range map[string]struct {
		own, workspace string
		want           repository.Locale
	}{
		"theirs":                       {own: "fr_FR", want: repository.LocaleFrFR},
		"the workspace's":              {workspace: "fr_FR", want: repository.LocaleFrFR},
		"the workspace never set one":  {want: repository.LocaleEnUS},
		"an unknown one is not theirs": {own: "xx_XX", workspace: "fr_FR", want: repository.LocaleFrFR},
		"nor the workspace's":          {workspace: "xx_XX", want: repository.LocaleEnUS},
	} {
		t.Run(name, func(t *testing.T) {
			i, m := getInstance(t)
			rows := pgxmock.NewRows(settingColumns)
			if tc.workspace != "" {
				rows.AddRow(ws, string(workspacesettings.DefaultLocale), tc.workspace, time.Now(), types.NullIDV7{})
			}
			if tc.own != "fr_FR" {
				expectRows(t, m, rows)
			}
			got, err := i.MemberLocale(t.Context(), ws, tc.own)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}
