package emoji_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/pkg/emoji"
)

func TestValid(t *testing.T) {
	for _, e := range []string{
		"👍", "👍🏽", "❤️", "🇫🇷", "1️⃣", "👨‍👩‍👧",
		"🏴\U000E0067\U000E0062\U000E0073\U000E0063\U000E0074\U000E007F", "™️", "👩🏽‍💻", "🏳️‍🌈", "🏽",
	} {
		assert.True(t, emoji.Valid(e), "%q", e)
	}
	for _, e := range []string{"", "a", "👍👍 ok", ":+1:", ":smile:", "\u200d👍", "1", "👍x", "\xff",
		"👍👍", "👍🏽👍", "🇫🇷🇫🇷", "🇫", "🇫🇷🇩", "1️⃣2️⃣", "❤️❤️", "👍‍",
	} {
		assert.False(t, emoji.Valid(e), "%q", e)
	}
}

func TestCustom(t *testing.T) {
	for reaction, want := range map[string]string{":party:": "party", ":thumbs-up_2:": "thumbs-up_2", ":ok:": "ok"} {
		got, ok := emoji.Custom(reaction)
		assert.True(t, ok, reaction)
		assert.Equal(t, want, got, reaction)
	}
	for _, reaction := range []string{"party", ":party", "party:", ":Party:", ":+1:", ":a:", "::", "👍", ":party::"} {
		_, ok := emoji.Custom(reaction)
		assert.False(t, ok, reaction)
	}
	assert.Equal(t, ":party:", emoji.CustomReaction("party"))
}
