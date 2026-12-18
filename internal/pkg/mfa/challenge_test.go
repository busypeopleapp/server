package mfa_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_StartChallenge(t *testing.T) {
	t.Run("asks for the user's kinds, recovery codes included while some are left", func(t *testing.T) {
		i, m := getInstance(t)
		totpOn(m, true)
		user := types.NewIDV7Random()
		pending := mfa.Pending{User: user, Method: "password"}

		expectFactors(m, user, totpRow(pgxmock.NewRows(factorColumns), user, "sealed", 0))
		m.read.ExpectQuery("-- name: CountRecoveryCodesLeft").WithArgs(user).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(3)))
		m.store.On("Set", mock.Anything, mock.MatchedBy(isChallengeKey), pending, mfa.ChallengeTTL).Return(nil).Once()

		c, err := i.StartChallenge(t.Context(), pending)
		require.NoError(t, err)
		assert.NotEmpty(t, c.Token)
		assert.Equal(t, []string{mfa.KindTOTP, mfa.KindRecoveryCode}, c.Factors)
		assert.Equal(t, mfa.ChallengeAttempts, c.AttemptsLeft)
		assert.False(t, c.Optional)
	})

	t.Run("leaves recovery codes out when none is left", func(t *testing.T) {
		i, m := getInstance(t)
		totpOn(m, true)
		user := types.NewIDV7Random()

		expectFactors(m, user, totpRow(pgxmock.NewRows(factorColumns), user, "sealed", 0))
		m.read.ExpectQuery("-- name: CountRecoveryCodesLeft").WithArgs(user).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(0)))
		m.store.On("Set", mock.Anything, mock.Anything, mock.Anything, mfa.ChallengeTTL).Return(nil).Once()

		c, err := i.StartChallenge(t.Context(), mfa.Pending{User: user})
		require.NoError(t, err)
		assert.Equal(t, []string{mfa.KindTOTP}, c.Factors)
	})
}

func TestInstance_PassChallenge(t *testing.T) {
	user := types.NewIDV7Random()
	pending := mfa.Pending{User: user, Method: "password"}
	cached := mustJSON(t, pending)

	t.Run("a right code passes and ends the challenge", func(t *testing.T) {
		i, m := getInstance(t)

		expectCached(t, m, "mfa_challenge:", cached)
		m.store.On("Incr", mock.Anything, mock.MatchedBy(isAttemptsKey), mfa.ChallengeTTL).Return(int64(1)).Once()
		m.write.ExpectExec("-- name: UseRecoveryCode").WithArgs(user, pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.store.On("Delete", mock.Anything, mock.Anything).Return().Twice()

		got, err := i.PassChallenge(t.Context(), "chal", mfa.KindRecoveryCode, "abcde-fghij")
		require.NoError(t, err)
		assert.Equal(t, pending, got)
	})

	t.Run("a wrong code tells the attempts left", func(t *testing.T) {
		i, m := getInstance(t)

		expectCached(t, m, "mfa_challenge:", cached)
		m.store.On("Incr", mock.Anything, mock.Anything, mfa.ChallengeTTL).Return(int64(2)).Once()
		m.write.ExpectExec("-- name: UseRecoveryCode").WithArgs(user, pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("UPDATE", 0))

		_, err := i.PassChallenge(t.Context(), "chal", mfa.KindRecoveryCode, "abcde-fghij")
		attempt, ok := errors.AsType[*mfa.InvalidAttemptError](err)
		require.True(t, ok)
		assert.Equal(t, mfa.ChallengeAttempts-2, attempt.AttemptsLeft)
		require.ErrorIs(t, err, mfa.ErrInvalidCode)
	})

	t.Run("the last wrong code ends the challenge", func(t *testing.T) {
		i, m := getInstance(t)

		expectCached(t, m, "mfa_challenge:", cached)
		m.store.On("Incr", mock.Anything, mock.Anything, mfa.ChallengeTTL).Return(int64(mfa.ChallengeAttempts)).Once()
		m.write.ExpectExec("-- name: UseRecoveryCode").WithArgs(user, pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("UPDATE", 0))
		m.store.On("Delete", mock.Anything, mock.Anything).Return().Twice()

		_, err := i.PassChallenge(t.Context(), "chal", mfa.KindRecoveryCode, "abcde-fghij")
		require.ErrorIs(t, err, mfa.ErrTooManyAttempts)
	})

	t.Run("no code is checked once the attempts are spent", func(t *testing.T) {
		i, m := getInstance(t)

		expectCached(t, m, "mfa_challenge:", cached)
		m.store.On("Incr", mock.Anything, mock.Anything, mfa.ChallengeTTL).
			Return(int64(mfa.ChallengeAttempts + 1)).
			Once()
		m.store.On("Delete", mock.Anything, mock.Anything).Return().Twice()

		_, err := i.PassChallenge(t.Context(), "chal", mfa.KindRecoveryCode, "abcde-fghij")
		require.ErrorIs(t, err, mfa.ErrTooManyAttempts)
	})

	t.Run("an unknown or expired challenge", func(t *testing.T) {
		i, m := getInstance(t)

		m.store.On("Get", mock.Anything, mock.Anything, mock.Anything).Return(errors.New("miss")).Once()

		_, err := i.PassChallenge(t.Context(), "chal", mfa.KindTOTP, "123456")
		require.ErrorIs(t, err, mfa.ErrChallengeExpired)
	})

	t.Run("only an optional challenge can be skipped", func(t *testing.T) {
		i, m := getInstance(t)

		expectCached(t, m, "mfa_challenge:", cached)
		_, err := i.PassChallenge(t.Context(), "chal", mfa.KindSkip, "")
		require.ErrorIs(t, err, mfa.ErrSkipNotAllowed)

		optional := pending
		optional.Optional = true
		expectCached(t, m, "mfa_challenge:", mustJSON(t, optional))
		m.store.On("Delete", mock.Anything, mock.Anything).Return().Twice()
		got, err := i.PassChallenge(t.Context(), "chal", mfa.KindSkip, "")
		require.NoError(t, err)
		assert.Equal(t, optional, got)
	})
}

// mustJSON is v in JSON, as the cache keeps it.
func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return b
}

func isChallengeKey(k string) bool { return strings.HasPrefix(k, "mfa_challenge:") }

func isAttemptsKey(k string) bool { return strings.HasPrefix(k, "mfa_challenge_attempts:") }
