package main

import (
	"runtime/debug"
	"testing"
)

func TestBuildVersion(t *testing.T) {
	const revision = "0123456789abcdef0123456789abcdef01234567"
	vcs := func(modified string) []debug.BuildSetting {
		return []debug.BuildSetting{
			{Key: "vcs", Value: "git"},
			{Key: "vcs.revision", Value: revision},
			{Key: "vcs.modified", Value: modified},
		}
	}
	module := func(version string, settings []debug.BuildSetting) *debug.BuildInfo {
		return &debug.BuildInfo{Main: debug.Module{Version: version}, Settings: settings}
	}

	tests := []struct {
		name string
		tag  string
		info *debug.BuildInfo
		want string
	}{
		{"release tag wins", "v1.0.0", module("v0.0.0-20261210120000-0123456789ab+dirty", vcs("true")), "v1.0.0"},
		{"release tag, no build info", "v1.0.0", nil, "v1.0.0"},
		{"clean checkout", "", module("v0.0.0-20261210120000-0123456789ab", vcs("false")), "0123456789ab"},
		{"dirty checkout", "", module("v0.0.0-20261210120000-0123456789ab+dirty", vcs("true")), "0123456789ab+dirty"},
		{"go install at a version", "", module("v1.2.3", nil), "v1.2.3"},
		{"devel build", "", module("(devel)", nil), "unknown"},
		{"no module version", "", &debug.BuildInfo{}, "unknown"},
		{"no build info", "", nil, "unknown"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := buildVersion(tt.tag, tt.info); got != tt.want {
				t.Errorf("buildVersion() = %q, want %q", got, tt.want)
			}
		})
	}
}
