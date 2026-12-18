package settings_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/settings"
)

func TestFullKey(t *testing.T) {
	full := settings.FullKey("common", "swagger_enabled")
	assert.Equal(t, settings.Key("common.swagger_enabled"), full)
	assert.True(t, settings.InCategory(string(full), "common"))
	assert.False(t, settings.InCategory(string(full), "comm"), "a category is a whole segment")
	assert.False(t, settings.InCategory("metrics.enabled", "common"))
}
