package chats_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/notifications"
)

func Test_Instance_DescribeBotNotJoined(t *testing.T) {
	i, _ := getInstance(t)
	l, err := i18n.Get(repository.LocaleEnUS)
	require.NoError(t, err)
	for data, want := range map[string]string{
		`{"name": "Minutes"}`:                  "Minutes did not join the call you invited it to",
		`{"name": "Minutes", "refused": true}`: "Minutes refused to join the call you invited it to",
		`{"name": "Minutes", "refused": true, "reason": {"en_US": "Not set\nup.", "fr_FR": "Non."}}`: "Minutes " +
			"refused to join the call you invited it to: Not set up.",
	} {
		line, ok := i.DescribeBotNotJoined(
			t.Context(),
			nil,
			notifications.Notification{Data: json.RawMessage(data)},
			"",
			l,
		)
		require.True(t, ok)
		assert.Equal(t, want, line.Text)
		assert.Equal(t, "Minutes", line.Subject)
	}
	_, ok := i.DescribeBotNotJoined(t.Context(), nil, notifications.Notification{Data: json.RawMessage(`{}`)}, "", l)
	assert.False(t, ok)
}
