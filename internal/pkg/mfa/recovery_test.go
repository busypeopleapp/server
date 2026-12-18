package mfa_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_NewRecoveryCodes(t *testing.T) {
	t.Run("replaces the codes of a user with a factor", func(t *testing.T) {
		i, m := getInstance(t)
		totpOn(m, true)
		user := types.NewIDV7Random()

		expectFactors(m, user, totpRow(pgxmock.NewRows(factorColumns), user, "sealed", 0))
		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: DeleteRecoveryCodesByUser").WithArgs(user).
			WillReturnResult(pgxmock.NewResult("DELETE", 10))
		m.write.ExpectExec("-- name: InsertRecoveryCodes").WithArgs(user, pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("INSERT", mfa.RecoveryCodesCount))
		m.write.ExpectCommit()
		subject := expectMail(t, m, user, "mfa_recovery_codes")

		codes, err := i.NewRecoveryCodes(t.Context(), user)
		require.NoError(t, err)
		assert.Equal(t, "Your recovery codes were replaced", subject())
		assert.Len(t, codes, mfa.RecoveryCodesCount)
		seen := map[string]bool{}
		for _, c := range codes {
			assert.False(t, seen[c], "codes are unique")
			seen[c] = true
		}
	})

	t.Run("a user without a factor gets none", func(t *testing.T) {
		i, m := getInstance(t)
		totpOn(m, true)
		user := types.NewIDV7Random()

		expectFactors(m, user, pgxmock.NewRows(factorColumns))
		_, err := i.NewRecoveryCodes(t.Context(), user)
		require.ErrorIs(t, err, mfa.ErrNoFactor)
	})
}
