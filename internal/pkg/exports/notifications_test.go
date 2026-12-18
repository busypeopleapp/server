package exports_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/exports"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/notifications"
)

func Test_Describe(t *testing.T) {
	for kind, text := range map[string]string{
		exports.NotificationReady:  "Your data export is ready",
		exports.NotificationFailed: "Your data export failed",
	} {
		line, ok := exports.Describe(t.Context(), nil, notifications.Notification{Kind: kind}, "", i18n.DefaultLocale)
		assert.True(t, ok)
		assert.Equal(t, text, line.Text)
	}
	_, ok := exports.Describe(t.Context(), nil, notifications.Notification{Kind: "other"}, "", i18n.DefaultLocale)
	assert.False(t, ok)
}
