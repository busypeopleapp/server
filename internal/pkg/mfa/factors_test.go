package mfa_test

import (
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_StartTOTP(t *testing.T) {
	t.Run("gives a URI and a secret that names the instance and the user", func(t *testing.T) {
		i, m := getInstance(t)
		totpOn(m, true)

		e := enroll(t, i, m, types.NewIDV7Random())
		assert.NotEmpty(t, e.enrollment.Ceremony)
		assert.Contains(t, e.enrollment.URI, "otpauth://totp/")
		assert.Contains(t, e.enrollment.URI, "app.example.com")
		assert.Contains(t, e.enrollment.URI, e.enrollment.Secret)
		assert.NotContains(t, string(e.cached), e.enrollment.Secret, "the cache keeps the secret sealed")
	})

	t.Run("refuses when the instance turned authenticator apps off", func(t *testing.T) {
		i, m := getInstance(t)
		totpOn(m, false)

		_, err := i.StartTOTP(t.Context(), types.NewIDV7Random(), "foo@bar.com")
		require.ErrorIs(t, err, mfa.ErrKindDisabled)
	})
}

func TestInstance_ConfirmTOTP(t *testing.T) {
	t.Run("the first factor comes with recovery codes", func(t *testing.T) {
		i, m := getInstance(t)
		totpOn(m, true)
		user := types.NewIDV7Random()
		e := enroll(t, i, m, user)

		expectCached(t, m, "mfa_enrollment:", e.cached)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: CountMFAFactorsByUser").WithArgs(user).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(0)))
		m.write.ExpectQuery("-- name: InsertMFAFactor").
			WithArgs(user, mfa.KindTOTP, "Phone", db.FromString(e.sealed), pgxmock.AnyArg()).
			WillReturnRows(totpRow(pgxmock.NewRows(factorColumns), user, e.sealed, 1))
		m.write.ExpectExec("-- name: DeleteRecoveryCodesByUser").WithArgs(user).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		m.write.ExpectExec("-- name: InsertRecoveryCodes").WithArgs(user, pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("INSERT", mfa.RecoveryCodesCount))
		m.write.ExpectCommit()
		m.store.On("Delete", mock.Anything, mock.Anything).Return().Once()
		subject := expectMail(t, m, user, "mfa_factor_added")

		factor, codes, err := i.ConfirmTOTP(t.Context(), user, e.enrollment.Ceremony, e.code(), " Phone ")
		require.NoError(t, err)
		assert.Equal(t, "A second factor was added to your account", subject())
		assert.Equal(t, mfa.KindTOTP, factor.Kind)
		assert.Len(t, codes, mfa.RecoveryCodesCount)
		assert.Regexp(t, `^[a-z2-7]{5}-[a-z2-7]{5}$`, codes[0])
	})

	t.Run("a later factor keeps the recovery codes", func(t *testing.T) {
		i, m := getInstance(t)
		totpOn(m, true)
		user := types.NewIDV7Random()
		e := enroll(t, i, m, user)

		expectCached(t, m, "mfa_enrollment:", e.cached)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: CountMFAFactorsByUser").WithArgs(user).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(1)))
		m.write.ExpectQuery("-- name: InsertMFAFactor").
			WithArgs(user, mfa.KindTOTP, "Authenticator app", db.FromString(e.sealed), pgxmock.AnyArg()).
			WillReturnRows(totpRow(pgxmock.NewRows(factorColumns), user, e.sealed, 1))
		m.write.ExpectCommit()
		m.store.On("Delete", mock.Anything, mock.Anything).Return().Once()

		_, codes, err := i.ConfirmTOTP(t.Context(), user, e.enrollment.Ceremony, e.code(), "")
		require.NoError(t, err)
		assert.Nil(t, codes)
	})

	t.Run("a wrong code adds nothing", func(t *testing.T) {
		i, m := getInstance(t)
		totpOn(m, true)
		user := types.NewIDV7Random()
		e := enroll(t, i, m, user)

		expectCached(t, m, "mfa_enrollment:", e.cached)

		_, _, err := i.ConfirmTOTP(t.Context(), user, e.enrollment.Ceremony, "000000x", "")
		require.ErrorIs(t, err, mfa.ErrInvalidCode)
	})

	t.Run("another user cannot confirm it", func(t *testing.T) {
		i, m := getInstance(t)
		totpOn(m, true)
		e := enroll(t, i, m, types.NewIDV7Random())

		expectCached(t, m, "mfa_enrollment:", e.cached)

		_, _, err := i.ConfirmTOTP(t.Context(), types.NewIDV7Random(), e.enrollment.Ceremony, e.code(), "")
		require.ErrorIs(t, err, mfa.ErrNoSuchEnrollment)
	})
}

func TestInstance_Verify(t *testing.T) {
	t.Run("accepts a code of an authenticator app once", func(t *testing.T) {
		i, m := getInstance(t)
		totpOn(m, true)
		user := types.NewIDV7Random()
		e := enroll(t, i, m, user)

		expectFactors(m, user, totpRow(pgxmock.NewRows(factorColumns), user, e.sealed, 0))
		m.write.ExpectExec("-- name: UseMFAFactorTOTPStep").WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		require.NoError(t, i.Verify(t.Context(), user, mfa.KindTOTP, e.code()))

		expectFactors(m, user, totpRow(pgxmock.NewRows(factorColumns), user, e.sealed, mfa.TOTPStep(time.Now())))
		m.write.ExpectExec("-- name: UseMFAFactorTOTPStep").WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("UPDATE", 0))
		require.ErrorIs(t, i.Verify(t.Context(), user, mfa.KindTOTP, e.code()), mfa.ErrInvalidCode)
	})

	t.Run("refuses a code that matches no app", func(t *testing.T) {
		i, m := getInstance(t)
		totpOn(m, true)
		user := types.NewIDV7Random()
		e := enroll(t, i, m, user)

		expectFactors(m, user, totpRow(pgxmock.NewRows(factorColumns), user, e.sealed, 0))
		require.ErrorIs(t, i.Verify(t.Context(), user, mfa.KindTOTP, "abcdef"), mfa.ErrInvalidCode)
	})

	t.Run("an app code is refused when the instance turned apps off", func(t *testing.T) {
		i, m := getInstance(t)
		totpOn(m, false)

		require.ErrorIs(t, i.Verify(t.Context(), types.NewIDV7Random(), mfa.KindTOTP, "123456"), mfa.ErrKindDisabled)
	})

	t.Run("uses up a recovery code, whatever its case, spaces and dashes", func(t *testing.T) {
		i, m := getInstance(t)
		user := types.NewIDV7Random()

		m.write.ExpectExec("-- name: UseRecoveryCode").WithArgs(user, pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		require.NoError(t, i.Verify(t.Context(), user, mfa.KindRecoveryCode, " ABCDE-fghij "))

		m.write.ExpectExec("-- name: UseRecoveryCode").WithArgs(user, pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("UPDATE", 0))
		require.ErrorIs(t, i.Verify(t.Context(), user, mfa.KindRecoveryCode, "abcdefghij"), mfa.ErrInvalidCode)
	})

	t.Run("an unknown kind matches nothing", func(t *testing.T) {
		i, _ := getInstance(t)

		require.ErrorIs(t, i.Verify(t.Context(), types.NewIDV7Random(), "sms", "123456"), mfa.ErrInvalidCode)
	})
}

func TestInstance_HasFactor(t *testing.T) {
	t.Run("an app counts while the instance allows apps", func(t *testing.T) {
		i, m := getInstance(t)
		totpOn(m, true)
		user := types.NewIDV7Random()

		expectFactors(m, user, totpRow(pgxmock.NewRows(factorColumns), user, "sealed", 0))
		has, err := i.HasFactor(t.Context(), user)
		require.NoError(t, err)
		assert.True(t, has)
	})

	t.Run("an app does not count once the instance turned apps off", func(t *testing.T) {
		i, m := getInstance(t)
		totpOn(m, false)
		user := types.NewIDV7Random()

		expectFactors(m, user, totpRow(pgxmock.NewRows(factorColumns), user, "sealed", 0))
		has, err := i.HasFactor(t.Context(), user)
		require.NoError(t, err)
		assert.False(t, has)
	})
}

func TestInstance_DeleteFactor(t *testing.T) {
	t.Run("removing the last factor drops the recovery codes and trusted browsers", func(t *testing.T) {
		i, m := getInstance(t)
		user, id := types.NewIDV7Random(), types.NewIDV7Random()

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: DeleteMFAFactor").WithArgs(id, user).
			WillReturnRows(pgxmock.NewRows([]string{"name"}).AddRow("Phone"))
		m.write.ExpectQuery("-- name: CountMFAFactorsByUser").WithArgs(user).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(0)))
		m.write.ExpectExec("-- name: DeleteRecoveryCodesByUser").WithArgs(user).
			WillReturnResult(pgxmock.NewResult("DELETE", 10))
		m.write.ExpectExec("-- name: DeleteTrustedBrowsersByUser").WithArgs(user).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		m.write.ExpectCommit()
		subject := expectMail(t, m, user, "mfa_factor_removed")

		require.NoError(t, i.DeleteFactor(t.Context(), user, id))
		assert.Equal(t, "A second factor was removed from your account", subject())
	})

	t.Run("another factor keeps them", func(t *testing.T) {
		i, m := getInstance(t)
		user, id := types.NewIDV7Random(), types.NewIDV7Random()

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: DeleteMFAFactor").WithArgs(id, user).
			WillReturnRows(pgxmock.NewRows([]string{"name"}).AddRow("Phone"))
		m.write.ExpectQuery("-- name: CountMFAFactorsByUser").WithArgs(user).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(1)))
		m.write.ExpectCommit()

		require.NoError(t, i.DeleteFactor(t.Context(), user, id))
	})

	t.Run("a factor of someone else is not found", func(t *testing.T) {
		i, m := getInstance(t)
		user, id := types.NewIDV7Random(), types.NewIDV7Random()

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: DeleteMFAFactor").WithArgs(id, user).
			WillReturnRows(pgxmock.NewRows([]string{"name"}))
		m.write.ExpectRollback()

		require.ErrorIs(t, i.DeleteFactor(t.Context(), user, id), mfa.ErrNoSuchFactor)
	})
}
