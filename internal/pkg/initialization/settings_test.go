package initialization_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/settings"
)

var settingColumns = []string{"key", "value", "type", "updated_at"}

func TestCheckSettings_AllAlreadySet(t *testing.T) {
	inst, m := getInstance(t, "")

	m.read.ExpectQuery("-- name: SelectSetting").
		WithArgs(string(settings.FullKey(settings.CommonCategory, settings.CommonInsecureMode))).
		WillReturnRows(pgxmock.NewRows(settingColumns).
			AddRow("common.insecure_mode", nil, "bool", nil))

	m.read.ExpectQuery("-- name: SelectSetting").
		WithArgs(string(settings.FullKey(settings.CommonCategory, settings.CommonAppDomain))).
		WillReturnRows(pgxmock.NewRows(settingColumns).
			AddRow("common.app_domain", nil, "string", nil))

	cont, err := inst.CheckSettings(t.Context())
	require.NoError(t, err)
	assert.True(t, cont, "should continue when all settings are set")
}

func TestCheckSettings_DBError(t *testing.T) {
	inst, m := getInstance(t, "")

	m.read.ExpectQuery("-- name: SelectSetting").
		WithArgs(string(settings.FullKey(settings.CommonCategory, settings.CommonInsecureMode))).
		WillReturnError(errors.New("db exploded"))

	cont, err := inst.CheckSettings(t.Context())
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to check setting")
	assert.False(t, cont)
}

func TestCheckSettings_PromptsInsecureMode(t *testing.T) {
	inst, m := getInstance(t, "y\nexample.com\n")

	m.read.ExpectQuery("-- name: SelectSetting").
		WithArgs(string(settings.FullKey(settings.CommonCategory, settings.CommonInsecureMode))).
		WillReturnError(pgx.ErrNoRows)

	m.settings.On("Set", mock.Anything, settings.CommonCategory, settings.CommonInsecureMode, true, mock.Anything).
		Return(nil)

	m.read.ExpectQuery("-- name: SelectSetting").
		WithArgs(string(settings.FullKey(settings.CommonCategory, settings.CommonAppDomain))).
		WillReturnError(pgx.ErrNoRows)

	m.settings.On("Set", mock.Anything, settings.CommonCategory, settings.CommonAppDomain, "example.com", mock.Anything).
		Return(nil)

	cont, err := inst.CheckSettings(t.Context())
	require.NoError(t, err)
	assert.True(t, cont)
}

func TestCheckSettings_InsecureModeNo(t *testing.T) {
	inst, m := getInstance(t, "N\nexample.com\n")

	m.read.ExpectQuery("-- name: SelectSetting").
		WithArgs(string(settings.FullKey(settings.CommonCategory, settings.CommonInsecureMode))).
		WillReturnError(pgx.ErrNoRows)

	m.settings.On("Set", mock.Anything, settings.CommonCategory, settings.CommonInsecureMode, false, mock.Anything).
		Return(nil)

	m.read.ExpectQuery("-- name: SelectSetting").
		WithArgs(string(settings.FullKey(settings.CommonCategory, settings.CommonAppDomain))).
		WillReturnError(pgx.ErrNoRows)

	m.settings.On("Set", mock.Anything, settings.CommonCategory, settings.CommonAppDomain, "example.com", mock.Anything).
		Return(nil)

	cont, err := inst.CheckSettings(t.Context())
	require.NoError(t, err)
	assert.True(t, cont)
}

func TestCheckSettings_SetError(t *testing.T) {
	inst, m := getInstance(t, "y\n")

	m.read.ExpectQuery("-- name: SelectSetting").
		WithArgs(string(settings.FullKey(settings.CommonCategory, settings.CommonInsecureMode))).
		WillReturnError(pgx.ErrNoRows)

	m.settings.On("Set", mock.Anything, settings.CommonCategory, settings.CommonInsecureMode, true, mock.Anything).
		Return(errors.New("set failed"))

	cont, err := inst.CheckSettings(t.Context())
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to set insecure mode")
	assert.False(t, cont)
}
