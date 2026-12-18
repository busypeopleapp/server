package auth_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/settings"
)

func Test_passwordEntropyBits(t *testing.T) {
	tests := []struct {
		name     string
		password string
		expected uint16
	}{
		{"empty", "", 0},
		{"only lowercase", "abcdefgh", 37},            // 8 * log2(26) ≈ 37.6
		{"only digits", "12345678", 26},               // 8 * log2(10) ≈ 26.6
		{"lower + upper", "Abcdefgh", 45},             // 8 * log2(52) ≈ 45.6
		{"lower + upper + digit", "Abcdefg1", 47},     // 8 * log2(62) ≈ 47.6
		{"all classes", "Abcdef1!", 52},               // 8 * log2(94) ≈ 52.4
		{"long all classes", "Abcdef1!Abcdef1!", 104}, // 16 * log2(94) ≈ 104.9
		{"let's use a classical", "correct horse battery staple", 164},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := auth.PasswordEntropyBits(tt.password)
			assert.Equal(t, tt.expected, res)
		})
	}
}

func Test_I_ValidatePassword(t *testing.T) {
	t.Run("empty password", func(t *testing.T) {
		i, _ := getInstance(t)

		err := i.ValidatePassword(t.Context(), "")
		require.ErrorIs(t, err, auth.ErrPasswordEmpty)
	})

	t.Run("too short", func(t *testing.T) {
		i, m := getInstance(t)

		m.settings.EXPECT().GetUint8(mock.Anything, settings.Key("auth"), settings.Key("password.min_length")).
			Return(uint8(10), nil).Once()

		err := i.ValidatePassword(t.Context(), "short")
		require.ErrorIs(t, err, auth.ErrPasswordTooSimple)
	})

	t.Run("min length setting error", func(t *testing.T) {
		i, m := getInstance(t)

		m.settings.EXPECT().GetUint8(mock.Anything, settings.Key("auth"), settings.Key("password.min_length")).
			Return(uint8(0), assert.AnError).Once()

		err := i.ValidatePassword(t.Context(), "password")
		require.Error(t, err)
	})

	t.Run("too simple entropy", func(t *testing.T) {
		i, m := getInstance(t)

		m.settings.EXPECT().GetUint8(mock.Anything, settings.Key("auth"), settings.Key("password.min_length")).
			Return(uint8(0), nil).Once()
		m.settings.EXPECT().GetUint16(mock.Anything, settings.Key("auth"), settings.Key("password.min_entropy_bits")).
			Return(uint16(60), nil).Once()

		err := i.ValidatePassword(t.Context(), "aaaa") // low entropy
		require.ErrorIs(t, err, auth.ErrPasswordTooSimple)
	})

	t.Run("min entropy setting error", func(t *testing.T) {
		i, m := getInstance(t)

		m.settings.EXPECT().GetUint8(mock.Anything, settings.Key("auth"), settings.Key("password.min_length")).
			Return(uint8(0), nil).Once()
		m.settings.EXPECT().GetUint16(mock.Anything, settings.Key("auth"), settings.Key("password.min_entropy_bits")).
			Return(uint16(0), assert.AnError).Once()

		err := i.ValidatePassword(t.Context(), "password")
		require.Error(t, err)
	})

	t.Run("common password rejected", func(t *testing.T) {
		i, m := getInstance(t)

		m.settings.EXPECT().GetUint8(mock.Anything, settings.Key("auth"), settings.Key("password.min_length")).
			Return(uint8(0), nil).Once()
		m.settings.EXPECT().GetUint16(mock.Anything, settings.Key("auth"), settings.Key("password.min_entropy_bits")).
			Return(uint16(0), nil).Once()
		m.settings.EXPECT().GetBool(mock.Anything, settings.Key("auth"), settings.Key("password.allow_common")).
			Return(false, nil).Once()

		err := i.ValidatePassword(t.Context(), "password")
		require.ErrorIs(t, err, auth.ErrPasswordTooCommon)
	})

	t.Run("common password allowed", func(t *testing.T) {
		i, m := getInstance(t)

		m.settings.EXPECT().GetUint8(mock.Anything, settings.Key("auth"), settings.Key("password.min_length")).
			Return(uint8(0), nil).Once()
		m.settings.EXPECT().GetUint16(mock.Anything, settings.Key("auth"), settings.Key("password.min_entropy_bits")).
			Return(uint16(0), nil).Once()
		m.settings.EXPECT().GetBool(mock.Anything, settings.Key("auth"), settings.Key("password.allow_common")).
			Return(true, nil).Once()

		err := i.ValidatePassword(t.Context(), "password")
		require.NoError(t, err)
	})

	t.Run("allow common setting error", func(t *testing.T) {
		i, m := getInstance(t)

		m.settings.EXPECT().GetUint8(mock.Anything, settings.Key("auth"), settings.Key("password.min_length")).
			Return(uint8(0), nil).Once()
		m.settings.EXPECT().GetUint16(mock.Anything, settings.Key("auth"), settings.Key("password.min_entropy_bits")).
			Return(uint16(0), nil).Once()
		m.settings.EXPECT().GetBool(mock.Anything, settings.Key("auth"), settings.Key("password.allow_common")).
			Return(false, assert.AnError).Once()

		err := i.ValidatePassword(t.Context(), "V3ryStr0ng!P@ss")
		require.Error(t, err)
	})

	t.Run("valid password", func(t *testing.T) {
		i, m := getInstance(t)

		m.settings.EXPECT().GetUint8(mock.Anything, settings.Key("auth"), settings.Key("password.min_length")).
			Return(uint8(8), nil).Once()
		m.settings.EXPECT().GetUint16(mock.Anything, settings.Key("auth"), settings.Key("password.min_entropy_bits")).
			Return(uint16(40), nil).Once()
		m.settings.EXPECT().GetBool(mock.Anything, settings.Key("auth"), settings.Key("password.allow_common")).
			Return(false, nil).Once()

		err := i.ValidatePassword(t.Context(), "V3ryStr0ng!P@ss")
		require.NoError(t, err)
	})
}

func expectValidPassword(m *mocks) {
	m.settings.EXPECT().GetUint8(mock.Anything, settings.Key("auth"), settings.Key("password.min_length")).
		Return(uint8(0), nil).Once()
	m.settings.EXPECT().GetUint16(mock.Anything, settings.Key("auth"), settings.Key("password.min_entropy_bits")).
		Return(uint16(0), nil).Once()
	m.settings.EXPECT().GetBool(mock.Anything, settings.Key("auth"), settings.Key("password.allow_common")).
		Return(true, nil).Once()
}

func Test_I_PasswordScore(t *testing.T) {
	t.Run("invalid password returns 0 and error", func(t *testing.T) {
		i, _ := getInstance(t)

		score, err := i.PasswordScore(t.Context(), "")
		require.ErrorIs(t, err, auth.ErrPasswordEmpty)
		assert.InDelta(t, float32(0), score, 0.001)
	})

	t.Run("strong entropy bits not set returns 0.5", func(t *testing.T) {
		i, m := getInstance(t)

		expectValidPassword(m)
		m.settings.EXPECT().
			GetUint16(mock.Anything, settings.Key("auth"), settings.Key("password.strong_entropy_bits")).
			Return(uint16(0), nil).
			Once()

		score, err := i.PasswordScore(t.Context(), "V3ryStr0ng!P@ss")
		require.NoError(t, err)
		assert.InDelta(t, float32(0.5), score, 0.001)
	})

	t.Run("strong entropy bits setting error", func(t *testing.T) {
		i, m := getInstance(t)

		expectValidPassword(m)
		m.settings.EXPECT().
			GetUint16(mock.Anything, settings.Key("auth"), settings.Key("password.strong_entropy_bits")).
			Return(uint16(0), assert.AnError).
			Once()

		score, err := i.PasswordScore(t.Context(), "V3ryStr0ng!P@ss")
		require.Error(t, err)
		assert.InDelta(t, float32(0), score, 0.001)
	})

	t.Run("entropy reaches strong threshold returns 1", func(t *testing.T) {
		i, m := getInstance(t)

		expectValidPassword(m)
		m.settings.EXPECT().
			GetUint16(mock.Anything, settings.Key("auth"), settings.Key("password.strong_entropy_bits")).
			Return(uint16(50), nil).
			Once()

		// "V3ryStr0ng!P@ss" has all char classes → log2(94)*15 ≈ 98 bits, well above 50
		score, err := i.PasswordScore(t.Context(), "V3ryStr0ng!P@ss")
		require.NoError(t, err)
		assert.InDelta(t, float32(1), score, 0.001)
	})

	t.Run("entropy below strong threshold returns ratio", func(t *testing.T) {
		i, m := getInstance(t)

		expectValidPassword(m)
		m.settings.EXPECT().
			GetUint16(mock.Anything, settings.Key("auth"), settings.Key("password.strong_entropy_bits")).
			Return(uint16(100), nil).
			Once()

		// "abcdefgh" → 8 * log2(26) ≈ 37 bits → 37/100 = 0.37
		score, err := i.PasswordScore(t.Context(), "abcdefgh")
		require.NoError(t, err)
		expected := float32(auth.PasswordEntropyBits("abcdefgh")) / float32(100)
		assert.InDelta(t, expected, score, 0.001)
	})
}
