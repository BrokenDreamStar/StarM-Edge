package updater

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/version"
)

// ManifestSchema is the only latest.json schema this updater understands.
// Keeping it explicit means a future layout change fails closed instead of
// installing a file the old client cannot verify.
const ManifestSchema = 1

var (
	sha256Pattern      = regexp.MustCompile("^[0-9a-f]{64}$")
	archiveNamePattern = regexp.MustCompile("^[A-Za-z0-9._-]+$")
)

// Manifest is the update manifest published as a GitHub release asset. It is
// fetched from the stable /releases/latest/download/latest.json address, so
// checking for updates needs no GitHub API quota or token.
type Manifest struct {
	Schema      int     `json:"schema"`
	Tag         string  `json:"tag"`
	Version     string  `json:"version"`
	PublishedAt string  `json:"published_at"`
	Assets      []Asset `json:"assets"`
}

// Asset describes one platform's archive and the executable inside it. Both
// size and sha256 refer to the unpacked executable, while Archive describes
// the file that is actually downloaded.
type Asset struct {
	Platform string  `json:"platform"`
	Name     string  `json:"name"`
	Size     int64   `json:"size"`
	SHA256   string  `json:"sha256"`
	Archive  Archive `json:"archive"`
}

// Archive is the compressed release artifact.
type Archive struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// AssetFor returns the entry for a platform. A release may legitimately omit
// a platform; callers must handle nil instead of assuming a download target.
func (m *Manifest) AssetFor(platform string) *Asset {
	for i := range m.Assets {
		if m.Assets[i].Platform == platform {
			return &m.Assets[i]
		}
	}
	return nil
}

// ParseManifest validates and parses latest.json. This is the updater's trust
// boundary: schema, tag/version consistency, platform, names, sizes and
// digests must all match the release workflow's rules. A bad manifest is
// rejected rather than repaired, because guessing could install the wrong
// file. Unknown platform entries are ignored for forward compatibility.
func ParseManifest(raw []byte) (*Manifest, error) {
	var manifest Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, fmt.Errorf("latest.json 不是合法 JSON：%w", err)
	}
	if manifest.Schema != ManifestSchema {
		return nil, fmt.Errorf("latest.json schema 不支持（%d）", manifest.Schema)
	}
	if !strings.HasPrefix(manifest.Tag, "v") {
		return nil, fmt.Errorf("发布 tag 非法：%q（应形如 v1.0.1）", manifest.Tag)
	}
	parsed, ok := version.ParseTag(manifest.Tag)
	if !ok {
		return nil, fmt.Errorf("发布 tag 非法：%q（应形如 v1.0.1 或 v1.0.1-2）", manifest.Tag)
	}
	if manifest.Version != parsed.Version {
		return nil, fmt.Errorf("清单版本不一致：tag %s 对应 %s，version 字段却是 %s",
			manifest.Tag, parsed.Version, manifest.Version)
	}
	if len(manifest.Assets) == 0 {
		return nil, errors.New("latest.json 没有任何产物条目")
	}

	knownPlatforms := []string{
		"darwin-arm64", "darwin-amd64",
		"linux-arm64", "linux-amd64",
		"windows-arm64", "windows-amd64",
	}
	seen := make(map[string]bool, len(manifest.Assets))
	for _, asset := range manifest.Assets {
		platform := strings.TrimSpace(asset.Platform)
		known := false
		for _, candidate := range knownPlatforms {
			if platform == candidate {
				known = true
				break
			}
		}
		if !known {
			continue
		}
		if seen[platform] {
			return nil, fmt.Errorf("平台 %s 在清单里出现两次", platform)
		}
		seen[platform] = true

		if asset.Name != version.ExecutableName(platform) {
			return nil, fmt.Errorf("平台 %s 的产物名不符：预期 %s，实际 %s",
				platform, version.ExecutableName(platform), asset.Name)
		}
		if asset.Size <= 0 || asset.Size > maxExecutableSize {
			return nil, fmt.Errorf("平台 %s 的产物大小非法（%d）", platform, asset.Size)
		}
		if !sha256Pattern.MatchString(strings.ToLower(asset.SHA256)) {
			return nil, fmt.Errorf("平台 %s 的 sha256 非法", platform)
		}

		kind := version.ArchiveKind(platform)
		if asset.Archive.Kind != kind {
			return nil, fmt.Errorf("平台 %s 的归档格式不符：预期 %s，实际 %s",
				platform, kind, asset.Archive.Kind)
		}
		expectedArchive := version.ArchiveName(manifest.Tag, platform)
		if !archiveNamePattern.MatchString(asset.Archive.Name) || asset.Archive.Name != expectedArchive {
			return nil, fmt.Errorf("平台 %s 的归档名不符：预期 %s，实际 %s",
				platform, expectedArchive, asset.Archive.Name)
		}
		if asset.Archive.Size <= 0 || asset.Archive.Size > maxArchiveSize {
			return nil, fmt.Errorf("平台 %s 的归档大小非法（%d）", platform, asset.Archive.Size)
		}
		if !sha256Pattern.MatchString(strings.ToLower(asset.Archive.SHA256)) {
			return nil, fmt.Errorf("平台 %s 的归档 sha256 非法", platform)
		}
	}
	if len(seen) == 0 {
		return nil, errors.New("latest.json 全部条目都是未知平台")
	}
	return &manifest, nil
}
