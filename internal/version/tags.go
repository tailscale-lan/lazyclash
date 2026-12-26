package version

import (
	"cmp"
	"regexp"
)

const (
	maxVersionSize = 80
	number         = `(0|[1-9][0-9]*)`
	core           = number + `\.` + number + `\.` + number
)

// Match the tag grammar in the release workflow. Only stable tags can be
// used for in-place upgrades. TUN also verifies prerelease artifacts.
var releaseTag = regexp.MustCompile(`^v` + core + `(-(alpha|beta|rc)\.` + number + `)?$`)

func IsReleaseTag(tag string) bool {
	return len(tag) <= maxVersionSize && releaseTag.MatchString(tag)
}

func IsStableTag(tag string) bool {
	return IsReleaseTag(tag) && IsStable(tag)
}

// Comparisons also accept a missing v and ignore SemVer build metadata.
// Those relaxed forms are never used to construct a download URL.
var stableVersion = regexp.MustCompile(`^v?` + core + `(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$`)

func IsStable(version string) bool {
	return len(version) <= maxVersionSize && stableVersion.MatchString(version)
}

// CompareStable returns the order of a relative to b, or false if either
// version is not comparable. Numeric components need not fit a machine int.
func CompareStable(a, b string) (int, bool) {
	if len(a) > maxVersionSize || len(b) > maxVersionSize {
		return 0, false
	}
	left, right := stableVersion.FindStringSubmatch(a), stableVersion.FindStringSubmatch(b)
	if left == nil || right == nil {
		return 0, false
	}
	for i := 1; i <= 3; i++ {
		if order := cmp.Compare(len(left[i]), len(right[i])); order != 0 {
			return order, true
		}
		if order := cmp.Compare(left[i], right[i]); order != 0 {
			return order, true
		}
	}
	return 0, true
}
