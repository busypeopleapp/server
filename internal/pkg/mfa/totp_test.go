package mfa_test

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/mfa"
)

// rfcSecret is the SHA-1 secret of the RFC 6238 test vectors.
var rfcSecret = []byte("12345678901234567890")

func TestTOTPCode_RFC6238(t *testing.T) {
	// RFC 6238 appendix B, SHA-1, truncated to 6 digits.
	for unix, want := range map[int64]string{
		59:          "287082",
		1111111109:  "081804",
		1111111111:  "050471",
		1234567890:  "005924",
		2000000000:  "279037",
		20000000000: "353130",
	} {
		assert.Equal(t, want, mfa.TOTPCode(rfcSecret, mfa.TOTPStep(time.Unix(unix, 0))), unix)
	}
}

func TestMatchTOTP(t *testing.T) {
	now := time.Unix(1111111111, 0)
	current := mfa.TOTPStep(now)

	t.Run("accepts the current step and one around it", func(t *testing.T) {
		for _, delta := range []int64{-1, 0, 1} {
			step, ok := mfa.MatchTOTP(rfcSecret, mfa.TOTPCode(rfcSecret, current+delta), now)
			require.True(t, ok, delta)
			assert.Equal(t, current+delta, step)
		}
	})

	t.Run("refuses steps further away", func(t *testing.T) {
		for _, delta := range []int64{-2, 2} {
			_, ok := mfa.MatchTOTP(rfcSecret, mfa.TOTPCode(rfcSecret, current+delta), now)
			assert.False(t, ok, delta)
		}
	})

	t.Run("ignores spaces, refuses other lengths", func(t *testing.T) {
		code := mfa.TOTPCode(rfcSecret, current)
		_, ok := mfa.MatchTOTP(rfcSecret, " "+code[:3]+" "+code[3:]+" ", now)
		assert.True(t, ok)
		_, ok = mfa.MatchTOTP(rfcSecret, code[:5], now)
		assert.False(t, ok)
		_, ok = mfa.MatchTOTP(rfcSecret, "", now)
		assert.False(t, ok)
	})
}

func TestTOTPSecret(t *testing.T) {
	secret, err := mfa.NewTOTPSecret()
	require.NoError(t, err)
	assert.Len(t, secret, 20)

	encoded := mfa.EncodeTOTPSecret(secret)
	assert.NotContains(t, encoded, "=")
	decoded, err := mfa.DecodeTOTPSecret(strings.ToLower(encoded))
	require.NoError(t, err)
	assert.Equal(t, secret, decoded)
}

func TestTOTPURI(t *testing.T) {
	uri := mfa.TOTPURI("app.example.com", "jo@example.com", rfcSecret)
	u, err := url.Parse(uri)
	require.NoError(t, err)
	assert.Equal(t, "otpauth", u.Scheme)
	assert.Equal(t, "totp", u.Host)
	assert.Equal(t, "/app.example.com:jo@example.com", u.Path)
	q := u.Query()
	assert.Equal(t, mfa.EncodeTOTPSecret(rfcSecret), q.Get("secret"))
	assert.Equal(t, "app.example.com", q.Get("issuer"))
	assert.Equal(t, "6", q.Get("digits"))
	assert.Equal(t, "30", q.Get("period"))
}
