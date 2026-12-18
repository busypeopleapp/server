package workspacesettings_test

import (
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
