package settings_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/settings"
)

func TestCommonAdminContact(t *testing.T) {
	specs, err := settings.GetSpecs(settings.CommonCategory, settings.CommonAdminContact)
	require.NoError(t, err)
	assert.Empty(t, specs.Default, "no contact by default")
	assert.False(t, specs.Public, "only workspace admins read it")
	assert.False(t, specs.Sensitive)

	require.NoError(t, specs.Validator(t.Context(), nil, "admin@example.com, +33 1 23 45 67 89"))
	require.NoError(t, specs.Validator(t.Context(), nil, strings.Repeat("é", settings.MaxAdminContactLength)))
	require.Error(t, specs.Validator(t.Context(), nil, strings.Repeat("a", settings.MaxAdminContactLength+1)))
}
