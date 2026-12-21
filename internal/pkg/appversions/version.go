package appversions

import (
	"regexp"
	"strconv"
)

// Version is a version of an app: major, minor and patch, and whether it
// is a pre-release (1.2.0-rc.1), which comes before its release.
type Version struct {
	core       [3]int
	prerelease bool
}

var (
	// versionRe is a semantic version, an optional v first: 1.2.3,
	// v1.2.3-rc.1, 1.2.3+build. Nine digits at most per number, so that
	// it fits an int.
	versionRe = regexp.MustCompile(
		`^v?([0-9]{1,9})\.([0-9]{1,9})\.([0-9]{1,9})(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$`,
	)
	// minVersionRe is a minimum version as the settings take it: 1.2.3,
	// an optional v first, no pre-release or build.
	minVersionRe = regexp.MustCompile(`^v?[0-9]{1,9}\.[0-9]{1,9}\.[0-9]{1,9}$`)
)

// ParseVersion reads an app's version (1.2.3, v1.2.3, 1.2.3-rc.1,
// 1.2.3+build); false for anything else, such as dev.
func ParseVersion(s string) (Version, bool) {
	m := versionRe.FindStringSubmatch(s)
	if m == nil {
		return Version{}, false
	}
	var v Version
	for i := range v.core {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return Version{}, false
		}
		v.core[i] = n
	}
	v.prerelease = m[4] != ""
	return v, true
}

// ValidMinVersion tells whether s is a minimum version as the settings
// take it: 1.2.3, an optional v first; empty is no minimum, and valid.
func ValidMinVersion(s string) bool {
	return s == "" || minVersionRe.MatchString(s)
}

// Less tells whether v comes before w. A pre-release comes before the
// release of the same version; two pre-releases of it are equal.
func (v Version) Less(w Version) bool {
	for i := range v.core {
		if v.core[i] != w.core[i] {
			return v.core[i] < w.core[i]
		}
	}
	return v.prerelease && !w.prerelease
}

// String writes the version as major.minor.patch, without its
// pre-release.
func (v Version) String() string {
	return strconv.Itoa(v.core[0]) + "." + strconv.Itoa(v.core[1]) + "." + strconv.Itoa(v.core[2])
}
