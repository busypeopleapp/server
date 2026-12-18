package labels_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/labels"
)

func Test_NormalizeName(t *testing.T) {
	t.Run("valid names are trimmed and composed", func(t *testing.T) {
		for in, want := range map[string]string{
			"\tpriority\n":     "priority",
			"customer-success": "customer-success",
			"v1.2_rc":          "v1.2_rc",
			"2026":             "2026",
			"état":            "état",
			"हिंदी":            "हिंदी",
			"น้ำ":              "น้ำ",
			"日本語":              "日本語",
		} {
			got, err := labels.NormalizeName(in)
			require.NoError(t, err, in)
			assert.Equal(t, want, got, in)
		}
	})

	t.Run("invalid names", func(t *testing.T) {
		for _, in := range []string{
			"", "  ", "customer-successes", "two words", "a:b", "a::b", "-x", ".x", "_x", "\"x\"", "x*", "x!", "[x]", "x,y", "\u0301x",
		} {
			_, err := labels.NormalizeName(in)
			assert.ErrorIs(t, err, labels.ErrInvalidName, in)
		}
	})

	t.Run("short names have 5 characters at most", func(t *testing.T) {
		got, err := labels.NormalizeShort(" CSM ")
		require.NoError(t, err)
		assert.Equal(t, "CSM", got)
		_, err = labels.NormalizeShort("CSM-xx")
		require.ErrorIs(t, err, labels.ErrInvalidShort)
		_, err = labels.NormalizeShort("")
		require.ErrorIs(t, err, labels.ErrInvalidShort)
	})
}
