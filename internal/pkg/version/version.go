// Package version holds the StarM-Edge release version shared by the REST API,
// the embedded admin console and the GitHub updater.
package version

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Version is the semantic version exposed by the API and the admin console.
// Release builds override it through -ldflags together with Release.
var Version = "1.0.0"

// Release is the full GitHub release tag injected at build time (for example
// "v1.1.0" or "v1.1.0-2"). Source builds leave it empty and fall back to
// "v"+Version, which still allows them to update to a published release.
var Release = ""

// releaseTagPattern accepts the tags produced by the release workflow:
// v1.2.3 for the first release of a version and v1.2.3-2 for a republish.
var releaseTagPattern = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)(?:-(\d+))?$`)

// ReleaseVersion is a parsed release tag.
type ReleaseVersion struct {
	// Tag keeps the original v-prefixed tag used for display and downloads.
	Tag string
	// Version is the semantic version without the v prefix.
	Version string
	// Build is the republish sequence for the same semantic version. The
	// first release has no suffix and is treated as zero.
	Build int
	// HasBuild reports whether the tag carried an explicit -N suffix.
	HasBuild bool
}

// ParseTag parses a release tag. It accepts an optional v prefix and an
// optional numeric republish suffix. Invalid tags return false so callers can
// refuse an update instead of guessing a version ordering.
func ParseTag(raw string) (ReleaseVersion, bool) {
	text := strings.TrimSpace(raw)
	match := releaseTagPattern.FindStringSubmatch(text)
	if match == nil {
		return ReleaseVersion{}, false
	}
	version := fmt.Sprintf("%d.%d.%d", atoi(match[1]), atoi(match[2]), atoi(match[3]))
	build := 0
	hasBuild := match[4] != ""
	if hasBuild {
		build = atoi(match[4])
	}
	tag := text
	if !strings.HasPrefix(tag, "v") {
		tag = "v" + tag
	}
	return ReleaseVersion{Tag: tag, Version: version, Build: build, HasBuild: hasBuild}, true
}

// Current returns the running build's release identity. A release build has
// an injected tag; a source build falls back to v<Version> with build zero.
func Current() ReleaseVersion {
	if parsed, ok := ParseTag(Release); ok {
		return parsed
	}
	fallback := strings.TrimPrefix(strings.TrimSpace(Version), "v")
	if parsed, ok := ParseTag("v" + fallback); ok {
		return parsed
	}
	return ReleaseVersion{Tag: "v" + fallback, Version: fallback}
}

// CompareVersions compares two semantic versions numerically and returns
// -1, 0 or 1. Invalid versions compare equal so callers should validate them
// before calling.
func CompareVersions(a, b string) int {
	pa := numericParts(a)
	pb := numericParts(b)
	for i := 0; i < 3; i++ {
		if pa[i] == pb[i] {
			continue
		}
		if pa[i] > pb[i] {
			return 1
		}
		return -1
	}
	return 0
}

// IsNewer reports whether latest is newer than current. When the semantic
// versions are equal the republish suffix decides, so v1.0.1-2 updates
// v1.0.1 while a first release never downgrades an explicit republish.
func IsNewer(latest, current ReleaseVersion) bool {
	if cmp := CompareVersions(latest.Version, current.Version); cmp != 0 {
		return cmp > 0
	}
	return latest.Build > current.Build
}

// PlatformKey maps a Go platform to the suffix used by release archives:
// darwin-arm64, linux-amd64, windows-amd64 and so on. Platforms outside the
// release matrix are rejected instead of downloading a wrong binary.
func PlatformKey(goos, goarch string) (string, bool) {
	switch goos {
	case "darwin", "linux", "windows":
	default:
		return "", false
	}
	switch goarch {
	case "amd64", "arm64":
		return goos + "-" + goarch, true
	default:
		return "", false
	}
}

// ExecutableName returns the file name inside a release archive.
func ExecutableName(platform string) string {
	if strings.HasPrefix(platform, "windows-") {
		return "starm-edge.exe"
	}
	return "starm-edge"
}

// ArchiveKind returns the archive format used for a platform.
func ArchiveKind(platform string) string {
	if strings.HasPrefix(platform, "windows-") {
		return "zip"
	}
	return "tar.gz"
}

// ArchiveExtension returns the file extension matching an archive kind.
func ArchiveExtension(kind string) string {
	if kind == "zip" {
		return ".zip"
	}
	return ".tar.gz"
}

// ArchiveName returns the deterministic archive name for a tag and platform.
// The release workflow and updater share this rule so a manifest can never
// point at an archive belonging to another version or platform.
func ArchiveName(tag, platform string) string {
	return fmt.Sprintf("starm-edge-%s-%s%s", tag, platform, ArchiveExtension(ArchiveKind(platform)))
}

func atoi(raw string) int {
	value, err := strconv.Atoi(raw)
	if err != nil || value < 0 {
		return 0
	}
	return value
}

func numericParts(raw string) [3]int {
	var out [3]int
	text := strings.TrimPrefix(strings.TrimSpace(raw), "v")
	parts := strings.Split(text, ".")
	for i := 0; i < len(parts) && i < 3; i++ {
		value, err := strconv.Atoi(parts[i])
		if err != nil || value < 0 {
			value = 0
		}
		out[i] = value
	}
	return out
}
