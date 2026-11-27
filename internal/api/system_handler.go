package api

import (
	"os"

	"github.com/labstack/echo/v5"

	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/version"
	"github.com/BrokenDreamStar/StarM-Edge/internal/sysinfo"
)

// systemInfoResponse is the payload of GET /api/v1/system/info: the static
// hardware profile, the latest sampler snapshot, the Go runtime view and the
// configured paths.
type systemInfoResponse struct {
	Version       string              `json:"version"`
	CollectedAt   int64               `json:"collected_at"`
	Host          sysinfo.HostInfo    `json:"host"`
	Metrics       sysinfo.Metrics     `json:"metrics"`
	Process       sysinfo.ProcessInfo `json:"process"`
	Paths         sysinfo.Paths       `json:"paths"`
	PublicIP      string              `json:"public_ip"`
	DatabaseBytes uint64              `json:"database_bytes"`
}

// systemInfo returns host, process and network metrics for the 概览 page.
func (s *Server) systemInfo(c *echo.Context) error {
	metrics := s.sysInfo.Latest()
	return ok(c, systemInfoResponse{
		Version:     version.Version,
		CollectedAt: metrics.CollectedAt,
		Host:        s.sysInfo.Host(),
		Metrics:     metrics,
		Process:     sysinfo.CollectProcess(version.Version, s.started),
		Paths: sysinfo.Paths{
			DataDir: s.cfg.DataDir,
			DBPath:  s.cfg.DBPath,
		},
		PublicIP:      s.publicIP(),
		DatabaseBytes: databaseSize(s.cfg.DBPath),
	})
}

func databaseSize(path string) uint64 {
	if path == "" {
		return 0
	}
	stat, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return uint64(stat.Size())
}

// publicIP prefers the most recently updated IPv4 DDNS task and falls back to
// the newest task of any family.
func (s *Server) publicIP() string {
	var tasks []model.DdnsTask
	if err := s.db.Where("last_ip <> ''").Order("updated_at DESC").Find(&tasks).Error; err != nil {
		return ""
	}
	for _, task := range tasks {
		if task.IPVersion == "ipv4" {
			return task.LastIP
		}
	}
	if len(tasks) > 0 {
		return tasks[0].LastIP
	}
	return ""
}
