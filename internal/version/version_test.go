package version

import (
	"runtime/debug"
	"testing"
)

func TestFormatAndShort(t *testing.T) {
	origVer, origCommit, origDate, origRead := Version, Commit, Date, readBuildInfo
	t.Cleanup(func() {
		Version, Commit, Date, readBuildInfo = origVer, origCommit, origDate, origRead
	})

	// Isolate from test binary's own build info.
	readBuildInfo = func() (*debug.BuildInfo, bool) { return nil, false }

	Version = "v1.2.3"
	Commit = "abcdef1234567890abcdef1234567890abcdef12"
	Date = "2026-12-20T00:00:00Z"

	if got := Short(); got != "v1.2.3" {
		t.Fatalf("Short() = %q, want v1.2.3", got)
	}
	want := "punkd v1.2.3 (commit abcdef123456, built 2026-12-20T00:00:00Z)"
	if got := Format("punkd"); got != want {
		t.Fatalf("Format() = %q, want %q", got, want)
	}

	Commit = ""
	Date = ""
	if got := Format("punk-mcp"); got != "punk-mcp v1.2.3" {
		t.Fatalf("Format() without commit/date = %q", got)
	}
}

// What ldflags set wins over the build info, and neither may leave the version blank.
func TestResolvedPrefersLdflags(t *testing.T) {
	origVer, origCommit, origDate, origRead := Version, Commit, Date, readBuildInfo
	t.Cleanup(func() {
		Version, Commit, Date, readBuildInfo = origVer, origCommit, origDate, origRead
	})
	stamped := func(version, modified string) func() (*debug.BuildInfo, bool) {
		return func() (*debug.BuildInfo, bool) {
			return &debug.BuildInfo{
				Main: debug.Module{Version: version},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "fedcba987654"},
					{Key: "vcs.time", Value: "2026-12-20T12:00:00Z"},
					{Key: "vcs.modified", Value: modified},
				},
			}, true
		}
	}
	for _, tc := range []struct {
		name                                  string
		version, commit, date                 string
		read                                  func() (*debug.BuildInfo, bool)
		wantVersion, wantCommit, wantDateTime string
	}{
		{"ldflags win", " v1.2.3 ", " abc ", " 2026-01-01 ", stamped("v0.4.0", "true"), "v1.2.3", "abc", "2026-01-01"},
		{"clean checkout", "dev", "", "", stamped("(devel)", "false"), "dev", "fedcba987654", "2026-12-20T12:00:00Z"},
		{"blank version", " ", "", "", stamped("v0.4.0", "false"), "v0.4.0", "fedcba987654", "2026-12-20T12:00:00Z"},
		{"build info without a version", "", "", "", stamped("", "false"), "dev", "fedcba987654", "2026-12-20T12:00:00Z"},
		{"no build info", "", "", "", func() (*debug.BuildInfo, bool) { return nil, false }, "dev", "", ""},
		{"build info without stamps", "dev", "", "", func() (*debug.BuildInfo, bool) { return &debug.BuildInfo{}, true }, "dev", "", ""},
	} {
		Version, Commit, Date, readBuildInfo = tc.version, tc.commit, tc.date, tc.read
		if v, c, d := Resolved(); v != tc.wantVersion || c != tc.wantCommit || d != tc.wantDateTime {
			t.Errorf("%s: got %q, %q, %q; want %q, %q, %q", tc.name, v, c, d, tc.wantVersion, tc.wantCommit, tc.wantDateTime)
		}
	}
}

func TestReadBuildInfoFallback(t *testing.T) {
	origVer, origCommit, origDate, origRead := Version, Commit, Date, readBuildInfo
	t.Cleanup(func() {
		Version, Commit, Date, readBuildInfo = origVer, origCommit, origDate, origRead
	})

	Version = "dev"
	Commit = ""
	Date = ""
	readBuildInfo = func() (*debug.BuildInfo, bool) {
		return &debug.BuildInfo{
			Main: debug.Module{Version: "v0.4.0"},
			Settings: []debug.BuildSetting{
				{Key: "vcs.revision", Value: "1234567890abcdef1234567890"},
				{Key: "vcs.time", Value: "2026-12-20T12:00:00Z"},
				{Key: "vcs.modified", Value: "true"},
			},
		}, true
	}

	if got := Short(); got != "v0.4.0" {
		t.Fatalf("Short() = %q, want v0.4.0", got)
	}
	want := "punkd v0.4.0 (commit 1234567890ab-dirty, committed 2026-12-20T12:00:00Z)"
	if got := Format("punkd"); got != want {
		t.Fatalf("Format() = %q, want %q", got, want)
	}
}

func TestMismatch(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"v0.4.0", "v0.4.0", false},
		{"v0.4.0", "0.4.0", false},
		{"v0.3.0", "v0.4.0", true},
		{"v0.4.0-rc.1", "v0.4.0", true},
		{"v0.4.0-beta.1", "v0.4.0", true},
		{"v0.4.0-beta1", "v0.4.0-beta1", false},
		{"dev", "v0.4.0", false},
		{"v0.4.0", "v0.4.1-0.20261228045811-6be77a615593", false}, // built from a checkout
		{"v0.4.0", "v0.4.0-rc.1.0.20261228045811-6be77a615593", false},
		{"v0.3.0-7-gabcdef1-dirty", "v0.4.0", false},
		{"v0.3.0-rc.1-7-gabcdef1", "v0.4.0", false},
		{"v0.3.0-dirty", "v0.4.0", false},
	} {
		if got := Mismatch(tc.a, tc.b); got != tc.want {
			t.Errorf("Mismatch(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}
