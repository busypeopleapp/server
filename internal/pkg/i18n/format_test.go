package i18n_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/i18n"
)

func Test_FormatDateIn(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	require.NoError(t, err)
	l := i18n.DefaultLocale
	winter := time.Date(2026, time.December, 31, 23, 19, 21, 0, time.UTC)
	summer := time.Date(2026, time.July, 1, 19, 19, 21, 0, time.UTC)

	assert.Equal(t, "January 1, 2027 12:19:21am (Europe/Paris)",
		i18n.FormatDateIn(l, winter, l.LongDateTime(), paris), "the day and the month follow")
	assert.Equal(t, "July 1, 2026 09:19:21pm (Europe/Paris)", i18n.FormatDateIn(l, summer, l.LongDateTime(), paris))
	assert.Equal(t, "July 1, 2026 07:19:21pm (UTC)", i18n.FormatDateIn(l, summer, l.LongDateTime(), time.UTC))
}
