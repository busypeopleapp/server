// Package version holds the software version.
package version

import "fmt"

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
	return semver
}

// Build returns the build version of the software.
func Build() string {
	return build
}

// Full returns the full version of the software.
func Full() string {
	if Build() != "" {
		return fmt.Sprintf("%s-%s", Semver(), Build())
	}
	return Semver()
}
