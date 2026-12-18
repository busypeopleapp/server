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

func TestFull(t *testing.T) {
	// With default empty build, Full equals Semver.
	assert.Equal(t, version.Semver(), version.Full())
}
