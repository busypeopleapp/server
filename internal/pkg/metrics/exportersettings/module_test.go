package exportersettings_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/metrics/exporter"
	"busypeople.tech/server/internal/pkg/metrics/exportersettings"
	"busypeople.tech/server/internal/pkg/settings"
	mocks "busypeople.tech/server/testhelpers/mocks/internals/metrics/exportersettings"
)

func TestInstance_Reload(t *testing.T) {
	values := map[settings.Key]string{
		exportersettings.SettingServerListen: ":9100",
		exportersettings.SettingTURNListen:   ":9102",
		exportersettings.SettingAllowedIPs:   "10.0.0.0/8",
		exportersettings.SettingToken:        "a-long-enough-token",
		exportersettings.SettingPrefix:       "toto",
	}
	for role, listen := range map[exporter.Role]string{exporter.RoleServer: ":9100", exporter.RoleTURN: ":9102"} {
		t.Run(string(role), func(t *testing.T) {
			s, e := mocks.NewSettings(t), mocks.NewExporter(t)
			s.EXPECT().GetBool(mock.Anything, exportersettings.SettingsCategory, exportersettings.SettingEnabled, true).
				Return(true, nil)
			s.EXPECT().GetString(mock.Anything, exportersettings.SettingsCategory, mock.Anything, true).
				RunAndReturn(func(_ context.Context, _, key settings.Key, _ ...bool) (string, error) {
					return values[key], nil
				})
			e.EXPECT().Apply(mock.Anything, exporter.Config{
				Enabled: true, Listen: listen, AllowedIPs: "10.0.0.0/8", Token: "a-long-enough-token", Prefix: "toto",
			}).Once()
			i := exportersettings.New(s, mocks.NewBroker(t), e, role, zap.NewNop())
			require.NoError(t, i.Reload(t.Context()))
		})
	}

	t.Run("settings that cannot be read change nothing", func(t *testing.T) {
		s := mocks.NewSettings(t)
		s.EXPECT().GetBool(mock.Anything, mock.Anything, mock.Anything, true).Return(false, errors.New("down"))
		i := exportersettings.New(s, mocks.NewBroker(t), mocks.NewExporter(t), exporter.RoleServer, zap.NewNop())
		require.Error(t, i.Reload(t.Context()))
	})
}
