package mfa_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

const origin = "https://app.example.com:8443"

func TestInstance_StartWebAuthn(t *testing.T) {
	t.Run("asks for a key of the instance's domain, without the port", func(t *testing.T) {
		i, m := getInstance(t)
		webauthnOn(m)
		user := types.NewIDV7Random()

		expectFactors(m, user, pgxmock.NewRows(factorColumns))
		m.store.On("Set", mock.Anything, mock.MatchedBy(func(k string) bool {
			return strings.HasPrefix(k, "mfa_enrollment:")
		}), mock.Anything, 10*time.Minute).Return(nil).Once()

		enr, err := i.StartWebAuthn(t.Context(), user, "foo@bar.com", types.NullIDV7{})
		require.NoError(t, err)
		assert.NotEmpty(t, enr.Ceremony)
		var opts struct {
			RP struct {
				ID string `json:"id"`
			} `json:"rp"`
			User struct {
				Name string `json:"name"`
			} `json:"user"`
		}
		require.NoError(t, json.Unmarshal(enr.Options, &opts))
		assert.Equal(t, "app.example.com", opts.RP.ID)
		assert.Equal(t, "foo@bar.com", opts.User.Name)
	})

	t.Run("refuses when the instance turned security keys off", func(t *testing.T) {
		i, m := getInstance(t)
		kindsOn(m, true, false)

		_, err := i.StartWebAuthn(t.Context(), types.NewIDV7Random(), "foo@bar.com", types.NullIDV7{})
		require.ErrorIs(t, err, mfa.ErrKindDisabled)
	})
}

func TestInstance_ConfirmWebAuthn(t *testing.T) {
	t.Run("adds the key, the first factor with recovery codes", func(t *testing.T) {
		i, m := getInstance(t)
		webauthnOn(m)
		user := types.NewIDV7Random()
		key := testhelpers.NewSoftKey(t)

		f := addKey(t, i, m, user, key)
		assert.Equal(t, mfa.KindWebAuthn, f.factor.Kind)
		assert.Len(t, f.codes, mfa.RecoveryCodesCount)
		assert.NotEmpty(t, f.record)
	})

	t.Run("a credential for another address adds nothing", func(t *testing.T) {
		i, m := getInstance(t)
		webauthnOn(m)
		user := types.NewIDV7Random()
		enr, cached := startEnrollment(t, i, m, user)

		expectCached(t, m, "mfa_enrollment:", cached)
		expectFactors(m, user, pgxmock.NewRows(factorColumns))
		credential := testhelpers.NewSoftKey(t).Create(t, enr.Options, "https://evil.example.com")

		_, _, err := i.ConfirmWebAuthn(t.Context(), user, enr.Ceremony, "", credential)
		require.ErrorIs(t, err, mfa.ErrInvalidCode)
	})

	t.Run("an invalid credential adds nothing", func(t *testing.T) {
		i, m := getInstance(t)
		webauthnOn(m)
		user := types.NewIDV7Random()
		enr, cached := startEnrollment(t, i, m, user)

		expectCached(t, m, "mfa_enrollment:", cached)

		_, _, err := i.ConfirmWebAuthn(t.Context(), user, enr.Ceremony, "", []byte(`{"id":"x"}`))
		require.ErrorIs(t, err, mfa.ErrInvalidCode)
	})

	t.Run("another user cannot confirm it", func(t *testing.T) {
		i, m := getInstance(t)
		webauthnOn(m)
		user := types.NewIDV7Random()
		enr, cached := startEnrollment(t, i, m, user)

		expectCached(t, m, "mfa_enrollment:", cached)

		_, _, err := i.ConfirmWebAuthn(t.Context(), types.NewIDV7Random(), enr.Ceremony, "", []byte(`{}`))
		require.ErrorIs(t, err, mfa.ErrNoSuchEnrollment)
	})
}

func TestInstance_Assertion(t *testing.T) {
	t.Run("the user's key confirms it is them and its sign count moves on", func(t *testing.T) {
		i, m := getInstance(t)
		webauthnOn(m)
		user := types.NewIDV7Random()
		key := testhelpers.NewSoftKey(t)
		f := addKey(t, i, m, user, key)

		a, cached := startAssertion(t, i, m, user, f)
		expectCached(t, m, "mfa_assertion:", cached)
		m.store.On("Delete", mock.Anything, mock.Anything).Return().Once()
		expectFactors(m, user, webauthnRow(pgxmock.NewRows(factorColumns), user, f))
		m.write.ExpectExec("-- name: UseMFAFactorWebAuthn").WithArgs(signCount(1), f.factor.ID).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))

		require.NoError(t, i.VerifyAssertion(t.Context(), user, a.Ceremony, key.Get(t, a.Options, origin)))
	})

	t.Run("another key is refused", func(t *testing.T) {
		i, m := getInstance(t)
		webauthnOn(m)
		user := types.NewIDV7Random()
		f := addKey(t, i, m, user, testhelpers.NewSoftKey(t))

		a, cached := startAssertion(t, i, m, user, f)
		expectCached(t, m, "mfa_assertion:", cached)
		m.store.On("Delete", mock.Anything, mock.Anything).Return().Once()
		expectFactors(m, user, webauthnRow(pgxmock.NewRows(factorColumns), user, f))

		other := testhelpers.NewSoftKey(t)
		err := i.VerifyAssertion(t.Context(), user, a.Ceremony, other.Get(t, a.Options, origin))
		require.ErrorIs(t, err, mfa.ErrInvalidCode)
	})

	t.Run("a user without a key gets ErrNoFactor", func(t *testing.T) {
		i, m := getInstance(t)
		webauthnOn(m)
		user := types.NewIDV7Random()

		expectFactors(m, user, totpRow(pgxmock.NewRows(factorColumns), user, "sealed", 0))

		_, err := i.StartAssertion(t.Context(), user, types.NullIDV7{})
		require.ErrorIs(t, err, mfa.ErrNoFactor)
	})

	t.Run("an unknown ceremony is ErrNoSuchEnrollment", func(t *testing.T) {
		i, m := getInstance(t)

		m.store.On("Get", mock.Anything, mock.Anything, mock.Anything).Return(assert.AnError).Once()

		err := i.VerifyAssertion(t.Context(), types.NewIDV7Random(), "nope", []byte(`{}`))
		require.ErrorIs(t, err, mfa.ErrNoSuchEnrollment)
	})
}

func TestInstance_ChallengeWebAuthn(t *testing.T) {
	i, m := getInstance(t)
	webauthnOn(m)
	user := types.NewIDV7Random()
	key := testhelpers.NewSoftKey(t)
	f := addKey(t, i, m, user, key)

	expectFactors(m, user, webauthnRow(pgxmock.NewRows(factorColumns), user, f))
	m.read.ExpectQuery("-- name: CountRecoveryCodesLeft").WithArgs(user).
		WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(10)))
	expectFactors(m, user, webauthnRow(pgxmock.NewRows(factorColumns), user, f))
	var cached []byte
	m.store.On("Set", mock.Anything, mock.MatchedBy(isChallengeKey), mock.Anything, mfa.ChallengeTTL).
		Return(nil).Run(func(args mock.Arguments) { cached = mustJSON(t, args.Get(2)) }).Once()

	c, err := i.StartChallenge(t.Context(), mfa.Pending{User: user, Method: "password"})
	require.NoError(t, err)
	assert.Equal(t, []string{mfa.KindWebAuthn, mfa.KindRecoveryCode}, c.Factors)
	require.NotEmpty(t, c.WebAuthn)

	expectCached(t, m, "mfa_challenge:", cached)
	m.store.On("Incr", mock.Anything, mock.MatchedBy(isAttemptsKey), mfa.ChallengeTTL).Return(int64(1)).Once()
	expectFactors(m, user, webauthnRow(pgxmock.NewRows(factorColumns), user, f))
	m.write.ExpectExec("-- name: UseMFAFactorWebAuthn").WithArgs(signCount(1), f.factor.ID).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	m.store.On("Delete", mock.Anything, mock.Anything).Return().Twice()

	got, err := i.PassChallenge(t.Context(), c.Token, mfa.KindWebAuthn, string(key.Get(t, c.WebAuthn, origin)))
	require.NoError(t, err)
	assert.Equal(t, user, got.User)
	assert.Nil(t, got.WebAuthn)
}

// webauthnOn turns security keys on, authenticator apps off, on an
// instance at the address of origin.
func webauthnOn(m *mocks) {
	kindsOn(m, false, true)
	m.settings.On("GetString", mock.Anything, settings.CommonCategory, settings.CommonAppDomain).
		Return("app.example.com:8443", nil).Maybe()
	m.workspaces.On("BuildLink", mock.Anything, mock.Anything, "/").Return(origin+"/", nil).Maybe()
}

// startEnrollment starts adding a security key for user, and returns it
// with what the cache kept of it.
func startEnrollment(t *testing.T, i *mfa.Instance, m *mocks, user types.IDV7) (mfa.WebAuthnEnrollment, []byte) {
	t.Helper()
	var cached []byte
	expectFactors(m, user, pgxmock.NewRows(factorColumns))
	m.store.On("Set", mock.Anything, mock.MatchedBy(func(k string) bool {
		return strings.HasPrefix(k, "mfa_enrollment:")
	}), mock.Anything, 10*time.Minute).Return(nil).Run(func(args mock.Arguments) {
		cached = mustJSON(t, args.Get(2))
	}).Once()
	enr, err := i.StartWebAuthn(t.Context(), user, "foo@bar.com", types.NullIDV7{})
	require.NoError(t, err)
	return enr, cached
}

// addedKey is a security key added and the credential record stored.
type addedKey struct {
	factor mfa.Factor
	codes  []string
	key    *testhelpers.SoftKey
	record []byte
}

// addKey adds key as the first factor of user.
func addKey(t *testing.T, i *mfa.Instance, m *mocks, user types.IDV7, key *testhelpers.SoftKey) addedKey {
	t.Helper()
	enr, cached := startEnrollment(t, i, m, user)
	f := addedKey{key: key}

	expectCached(t, m, "mfa_enrollment:", cached)
	expectFactors(m, user, pgxmock.NewRows(factorColumns))
	m.write.ExpectBegin()
	m.write.ExpectQuery("-- name: CountMFAFactorsByUser").WithArgs(user).
		WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(0)))
	id := types.NewIDV7Random()
	m.write.ExpectQuery("-- name: InsertMFAFactorWebAuthn").
		WithArgs(user, "Security key", key.ID, capture(&f.record)).
		WillReturnRows(pgxmock.NewRows(factorColumns).AddRow(id, user, mfa.KindWebAuthn, "Security key",
			db.FromStringPTR(nil), int64(0), time.Now(), db.FromTimePTR(nil), key.ID, []byte(`{}`)))
	m.write.ExpectExec("-- name: DeleteRecoveryCodesByUser").WithArgs(user).
		WillReturnResult(pgxmock.NewResult("DELETE", 0))
	m.write.ExpectExec("-- name: InsertRecoveryCodes").WithArgs(user, pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("INSERT", mfa.RecoveryCodesCount))
	m.write.ExpectCommit()
	m.store.On("Delete", mock.Anything, mock.Anything).Return().Once()

	var err error
	f.factor, f.codes, err = i.ConfirmWebAuthn(t.Context(), user, enr.Ceremony, "", key.Create(t, enr.Options, origin))
	require.NoError(t, err)
	return f
}

// startAssertion asks user for a key, and returns the assertion with what
// the cache kept of it.
func startAssertion(t *testing.T, i *mfa.Instance, m *mocks, user types.IDV7, f addedKey) (mfa.Assertion, []byte) {
	t.Helper()
	var cached []byte
	expectFactors(m, user, webauthnRow(pgxmock.NewRows(factorColumns), user, f))
	m.store.On("Set", mock.Anything, mock.MatchedBy(func(k string) bool {
		return strings.HasPrefix(k, "mfa_assertion:")
	}), mock.Anything, 10*time.Minute).Return(nil).Run(func(args mock.Arguments) {
		cached = mustJSON(t, args.Get(2))
	}).Once()
	a, err := i.StartAssertion(t.Context(), user, types.NullIDV7{})
	require.NoError(t, err)
	return a, cached
}

// webauthnRow is the stored security key f of user.
func webauthnRow(rows *pgxmock.Rows, user types.IDV7, f addedKey) *pgxmock.Rows {
	return rows.AddRow(f.factor.ID, user, mfa.KindWebAuthn, f.factor.Name, db.FromStringPTR(nil), int64(0),
		time.Now(), db.FromTimePTR(nil), f.key.ID, f.record)
}

// captured is a pgxmock argument that keeps the bytes it is given.
type captured struct{ to *[]byte }

// Match keeps v.
func (c captured) Match(v any) bool {
	b, ok := v.([]byte)
	*c.to = b
	return ok
}

func capture(to *[]byte) captured {
	return captured{to: to}
}

// signCount matches a credential record of the given sign count.
type signCount uint32

// Match checks the sign count of the record v.
func (s signCount) Match(v any) bool {
	b, ok := v.([]byte)
	if !ok {
		return false
	}
	var record struct {
		Authenticator struct {
			SignCount uint32 `json:"signCount"`
		} `json:"authenticator"`
	}
	return json.Unmarshal(b, &record) == nil && record.Authenticator.SignCount == uint32(s)
}
