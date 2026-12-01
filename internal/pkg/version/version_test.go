package version

import "testing"

func TestParseTag(t *testing.T) {
	tests := []struct {
		raw      string
		ok       bool
		tag      string
		version  string
		build    int
		hasBuild bool
	}{
		{raw: "v1.2.3", ok: true, tag: "v1.2.3", version: "1.2.3"},
		{raw: "1.2.3", ok: true, tag: "v1.2.3", version: "1.2.3"},
		{raw: "v1.2.3-4", ok: true, tag: "v1.2.3-4", version: "1.2.3", build: 4, hasBuild: true},
		{raw: "v1.2", ok: false},
		{raw: "v1.2.3-beta", ok: false},
		{raw: "", ok: false},
	}
	for _, test := range tests {
		got, ok := ParseTag(test.raw)
		if ok != test.ok {
			t.Fatalf("ParseTag(%q) ok=%v, want %v", test.raw, ok, test.ok)
		}
		if !ok {
			continue
		}
		if got.Tag != test.tag || got.Version != test.version || got.Build != test.build || got.HasBuild != test.hasBuild {
			t.Fatalf("ParseTag(%q)=%+v", test.raw, got)
		}
	}
}

func TestCompareAndNewer(t *testing.T) {
	if CompareVersions("1.2.3", "1.2.4") != -1 {
		t.Fatal("1.2.3 should be older than 1.2.4")
	}
	if CompareVersions("2.0.0", "1.9.9") != 1 {
		t.Fatal("2.0.0 should be newer than 1.9.9")
	}
	if CompareVersions("1.2.3", "1.2.3") != 0 {
		t.Fatal("equal versions should compare equal")
	}

	first, _ := ParseTag("v1.2.3")
	republish, _ := ParseTag("v1.2.3-2")
	newer, _ := ParseTag("v1.2.4")
	if !IsNewer(republish, first) {
		t.Fatal("republish should update the first release")
	}
	if IsNewer(first, republish) {
		t.Fatal("first release must not downgrade a republish")
	}
	if !IsNewer(newer, republish) {
		t.Fatal("higher semantic version should win")
	}
}

func TestPlatformAndArchiveNames(t *testing.T) {
	if key, ok := PlatformKey("darwin", "arm64"); !ok || key != "darwin-arm64" {
		t.Fatalf("darwin/arm64 => %q, %v", key, ok)
	}
	if _, ok := PlatformKey("linux", "386"); ok {
		t.Fatal("linux/386 is outside the release matrix")
	}
	if name := ExecutableName("windows-amd64"); name != "starm-edge.exe" {
		t.Fatalf("windows executable = %q", name)
	}
	if name := ExecutableName("linux-amd64"); name != "starm-edge" {
		t.Fatalf("linux executable = %q", name)
	}
	if name := ArchiveName("v1.0.0", "windows-amd64"); name != "starm-edge-v1.0.0-windows-amd64.zip" {
		t.Fatalf("windows archive = %q", name)
	}
	if name := ArchiveName("v1.0.0", "linux-amd64"); name != "starm-edge-v1.0.0-linux-amd64.tar.gz" {
		t.Fatalf("linux archive = %q", name)
	}
}

func TestCurrentFallsBackToVersion(t *testing.T) {
	oldVersion, oldRelease := Version, Release
	t.Cleanup(func() {
		Version = oldVersion
		Release = oldRelease
	})

	Version = "1.0.0"
	Release = ""
	if current := Current(); current.Tag != "v1.0.0" || current.Version != "1.0.0" || current.Build != 0 {
		t.Fatalf("fallback current = %+v", current)
	}

	Release = "v1.1.0-3"
	if current := Current(); current.Tag != "v1.1.0-3" || current.Build != 3 {
		t.Fatalf("injected current = %+v", current)
	}
}
