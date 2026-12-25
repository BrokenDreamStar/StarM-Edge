// Package updater implements GitHub Releases based self-update for the
// StarM-Edge single-file server binary.
//
// The release workflow publishes per-platform archives plus latest.json at the
// stable /releases/latest/download/latest.json address. Updating needs no
// GitHub API token and no HTML scraping: one manifest request yields the tag,
// archive names, sizes and sha256 digests. Downloads are verified before the
// running executable is replaced, and the process then restarts itself.
package updater

import "time"

// Update phases. A completed update restarts the process, so "restarting" is
// the last phase the old process can report.
const (
	PhaseIdle        = "idle"
	PhaseDownloading = "downloading"
	PhaseVerifying   = "verifying"
	PhaseInstalling  = "installing"
	PhaseRestarting  = "restarting"
	PhaseError       = "error"
)

const (
	defaultBaseURL = "https://github.com"
	defaultRepo    = "BrokenDreamStar/StarM-Edge"
	userAgent      = "StarM-Edge-Updater"
)

// CheckResult is returned by GET /api/v1/system/update/check. An error in this
// payload means GitHub or the release manifest could not be reached; it is an
// external condition rather than an API failure, so the endpoint still returns
// HTTP 200. Error contains only a user-level message; concrete details go to
// the server log.
type CheckResult struct {
	Current     CurrentInfo `json:"current"`
	Latest      *LatestInfo `json:"latest"`
	HasUpdate   bool        `json:"has_update"`
	Error       string      `json:"error"`
	CheckedAt   int64       `json:"checked_at"`
	ReleasesURL string      `json:"releases_url"`
}

// CurrentInfo describes the running build.
type CurrentInfo struct {
	Version   string `json:"version"`
	Release   string `json:"release"`
	Platform  string `json:"platform"`
	Supported bool   `json:"supported"`
	PID       int    `json:"pid"`
}

// LatestInfo is the release summary exposed to the console. Download URLs
// stay on the server so the browser never chooses an arbitrary address.
type LatestInfo struct {
	Tag             string `json:"tag"`
	Version         string `json:"version"`
	PublishedAt     string `json:"published_at"`
	HTMLURL         string `json:"html_url"`
	AssetName       string `json:"asset_name"`
	AssetSize       int64  `json:"asset_size"`
	DownloadedBytes int64  `json:"downloaded_bytes"`
}

// State is the progress snapshot returned by GET /api/v1/system/update/status.
type State struct {
	Phase       string `json:"phase"`
	Tag         string `json:"tag"`
	Received    int64  `json:"received"`
	Total       *int64 `json:"total"`
	Speed       int64  `json:"speed"`
	Resumed     bool   `json:"resumed"`
	ResumedFrom int64  `json:"resumed_from"`
	Error       string `json:"error"`
	StartedAt   int64  `json:"started_at"`
}

func (s State) active() bool {
	switch s.Phase {
	case PhaseDownloading, PhaseVerifying, PhaseInstalling, PhaseRestarting:
		return true
	default:
		return false
	}
}

func (s State) clone() State {
	copied := s
	if s.Total != nil {
		total := *s.Total
		copied.Total = &total
	}
	return copied
}

func (r CheckResult) clone() CheckResult {
	copied := r
	if r.Latest != nil {
		latest := *r.Latest
		copied.Latest = &latest
	}
	return copied
}

func int64Ptr(value int64) *int64 { return &value }

// nowTime and nowMillis are variables so tests can keep timestamps deterministic.
var (
	nowTime   = time.Now
	nowMillis = func() int64 { return nowTime().UnixMilli() }
)
