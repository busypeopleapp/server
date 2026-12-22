package version_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/pkg/version"
)

func TestSemver(t *testing.T) {
	assert.NotEmpty(t, version.Semver())
}

func TestBuild(_ *testing.T) {
	// Build is empty by default, set at compile time via ldflags.
	_ = version.Build()
}

func TestFromEnvironment(t *testing.T) {
	built := version.Semver()

	t.Setenv(version.EnvSemver, "v1.2.3")
	t.Setenv(version.EnvBuild, "abc1234")
	assert.Equal(t, "v1.2.3", version.Semver())
	assert.Equal(t, "abc1234", version.Build())
	assert.Equal(t, "v1.2.3-abc1234", version.Full())

	t.Setenv(version.EnvSemver, "")
	assert.Equal(t, built, version.Semver())
}

func TestFull(t *testing.T) {
	// With default empty build, Full equals Semver.
	assert.Equal(t, version.Semver(), version.Full())
}
