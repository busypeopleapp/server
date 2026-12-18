package mfa_test

import (
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_SignIn(t *testing.T) {
	user, ws := types.NewIDV7Random(), types.NewIDV7Random()
	inWorkspace := mfa.Pending{User: user, Workspace: types.NewNullIDV7FromIDV7(&ws), Method: "password"}

	t.Run("a user without a factor signs in when nothing requires one", func(t *testing.T) {
		i, m := getInstance(t)
		totpOn(m, true)

		expectFactors(m, user, pgxmock.NewRows(factorColumns))
		required(m, ws, false)

		out, err := i.SignIn(t.Context(), inWorkspace, "")
		require.NoError(t, err)
		assert.Equal(t, mfa.Outcome{}, out)
	})

	t.Run("a user without a factor must add one where the workspace requires it", func(t *testing.T) {
		i, m := getInstance(t)
		totpOn(m, true)

		expectFactors(m, user, pgxmock.NewRows(factorColumns))
		required(m, ws, true)

		out, err := i.SignIn(t.Context(), inWorkspace, "")
		require.NoError(t, err)
		assert.True(t, out.EnrollmentRequired)
	})

	t.Run("a requirement means nothing while the instance turned apps off", func(t *testing.T) {
		i, m := getInstance(t)
		totpOn(m, false)

		expectFactors(m, user, pgxmock.NewRows(factorColumns))
		required(m, ws, true)

		out, err := i.SignIn(t.Context(), inWorkspace, "")
		require.NoError(t, err)
		assert.False(t, out.EnrollmentRequired)
	})

	t.Run("a user with a factor gets a challenge, not optional where it is required", func(t *testing.T) {
		i, m := getInstance(t)
		totpOn(m, true)
		pending := inWorkspace
		pending.Optional = true

		expectFactors(m, user, totpRow(pgxmock.NewRows(factorColumns), user, "sealed", 0))
		required(m, ws, true)
		m.read.ExpectQuery("-- name: SelectTrustedBrowserByToken").WithArgs(pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows(browserColumns))
		expectFactors(m, user, totpRow(pgxmock.NewRows(factorColumns), user, "sealed", 0))
		m.read.ExpectQuery("-- name: CountRecoveryCodesLeft").WithArgs(user).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(10)))
		m.store.On("Set", mock.Anything, mock.Anything, mock.MatchedBy(func(p mfa.Pending) bool {
			return !p.Optional
		}), mfa.ChallengeTTL).Return(nil).Once()

		out, err := i.SignIn(t.Context(), pending, "stale-device")
		require.NoError(t, err)
		require.NotNil(t, out.Challenge)
		assert.False(t, out.Challenge.Optional)
	})

	t.Run("a trusted browser skips the challenge", func(t *testing.T) {
		i, m := getInstance(t)
		totpOn(m, true)

		expectFactors(m, user, totpRow(pgxmock.NewRows(factorColumns), user, "sealed", 0))
		required(m, ws, false)
		m.read.ExpectQuery("-- name: SelectTrustedBrowserByToken").WithArgs(pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows(browserColumns).
				AddRow(types.NewIDV7Random(), user, ws, "hash", "Firefox", time.Now(), time.Now()))
		trustDays(m, ws, 30)
		m.write.ExpectExec("-- name: RotateTrustedBrowser").WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), "hash").
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))

		out, err := i.SignIn(t.Context(), inWorkspace, "device")
		require.NoError(t, err)
		assert.Nil(t, out.Challenge)
		assert.True(t, out.MFA)
		assert.NotEmpty(t, out.Device.Token)
	})

	t.Run("outside a workspace, a user with a factor always gets a challenge", func(t *testing.T) {
		i, m := getInstance(t)
		totpOn(m, true)

		expectFactors(m, user, totpRow(pgxmock.NewRows(factorColumns), user, "sealed", 0))
		expectFactors(m, user, totpRow(pgxmock.NewRows(factorColumns), user, "sealed", 0))
		m.read.ExpectQuery("-- name: CountRecoveryCodesLeft").WithArgs(user).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(0)))
		m.store.On("Set", mock.Anything, mock.Anything, mock.Anything, mfa.ChallengeTTL).Return(nil).Once()

		out, err := i.SignIn(t.Context(), mfa.Pending{User: user}, "device")
		require.NoError(t, err)
		require.NotNil(t, out.Challenge)
	})
}

func TestInstance_RequiredForInstanceAdmins(t *testing.T) {
	i, m := getInstance(t)

	m.settings.On("GetBool", mock.Anything, mfa.SettingsCategory, mfa.SettingRequiredForInstanceAdmins).
		Return(true, nil).Once()
	on, err := i.RequiredForInstanceAdmins(t.Context())
	require.NoError(t, err)
	assert.True(t, on)
}

// required makes the workspace require a second factor or not.
func required(m *mocks, ws types.IDV7, on bool) {
	m.wsSettings.On("Bool", mock.Anything, ws, mfa.WorkspaceRequired).Return(on, nil).Once()
}
