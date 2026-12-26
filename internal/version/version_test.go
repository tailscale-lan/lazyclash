package version

import (
	"runtime/debug"
	"strings"
	"testing"
)

func TestDevelopmentVersion(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	for _, tc := range []struct{ vcs, revision, modified, want string }{
		{"git", sha, "false", "dev (01234567)"},
		{"git", sha, "true", "dev (01234567-dirty)"},
		{"git", strings.Repeat("ab", 32), "true", "dev (abababab-dirty)"},
		{"git", "", "true", "dev"},
		{"git", "bad", "false", "dev"},
		{"git", sha[:39] + "\n", "true", "dev"},
		{"hg", sha, "true", "dev"},
		{"", "", "", "dev"},
	} {
		got := formatDevelopment([]debug.BuildSetting{
			{Key: "vcs.modified", Value: tc.modified},
			{Key: "vcs", Value: tc.vcs},
			{Key: "vcs.revision", Value: tc.revision},
		})
		if got != tc.want {
			t.Errorf("%+v: got %q", tc, got)
		}
	}
}

func TestReleaseIdentity(t *testing.T) {
	original := Current
	defer func() { Current = original }()
	for _, tc := range []struct {
		tag                         string
		release, stable, comparable bool
	}{
		{"v0.1.0", true, true, true},
		{"v1.2.3-rc.1", true, false, false},
		{"v2.0.0-alpha.0", true, false, false},
		{"v1.2.3-beta.01", false, false, false},
		{"v1.2.3+test", false, false, true},
		{"1.2.3", false, false, true},
		{"dev (01234567-dirty)", false, false, false},
		{"dev", false, false, false},
		{"v1.2." + strings.Repeat("1", 80), false, false, false},
	} {
		Current = tc.tag
		if IsDev() != (tc.tag == "dev") || IsReleaseTag(tc.tag) != tc.release || IsStableTag(tc.tag) != tc.stable || IsStable(tc.tag) != tc.comparable {
			t.Errorf("incorrect classification for %q", tc.tag)
		}
		if !IsDev() && Display() != tc.tag {
			t.Errorf("unexpected decoration on %q", tc.tag)
		}
	}
}
