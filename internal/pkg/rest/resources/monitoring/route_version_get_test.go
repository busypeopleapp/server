package monitoring_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/resources/monitoring"
	"busypeople.tech/server/pkg/version"
)

func TestHandleVersion(t *testing.T) {
	r, _ := getInstance(t)

	resp, err := r.HandleVersion(t.Context(), monitoring.VersionGetInput{})

	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	out, ok := resp.Response.(monitoring.VersionOutput)
	require.True(t, ok)
	assert.Equal(t, version.Semver(), out.Version)
	assert.Equal(t, version.Build(), out.Build)
}
