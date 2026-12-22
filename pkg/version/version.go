// Package version holds the software version.
package version

import (
	"fmt"
	"os"
)

// The environment variables that replace the version and the build the
// binary was built with. The image of a release sets them, when it is made
// from an image built before the release (deployments/Dockerfile.release).
const (
	EnvSemver = "BUSYPEOPLE_VERSION"
	EnvBuild  = "BUSYPEOPLE_BUILD"
)

// Variables, not constants: release builds set them with
// -ldflags "-X busypeople.tech/server/pkg/version.semver=v1.2.3"
// (and .build), which only works on string variables.
//
//nolint:gochecknoglobals // Set at link time by -ldflags -X.
var (
	semver = "0.0.0"
	build  = ""
)

// Semver returns the semver version of the software.
func Semver() string {
	return fromEnv(EnvSemver, semver)
}

// Build returns the build version of the software.
func Build() string {
	return fromEnv(EnvBuild, build)
}

// Full returns the full version of the software.
func Full() string {
	if Build() != "" {
		return fmt.Sprintf("%s-%s", Semver(), Build())
	}
	return Semver()
}

func fromEnv(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}
