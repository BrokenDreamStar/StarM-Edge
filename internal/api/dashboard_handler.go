package api

import (
	"runtime"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
)

type dashboardStats struct {
	MemoryAlloc    uint64 `json:"memory_alloc"`
	Goroutines     int    `json:"goroutines"`
	UptimeSeconds  int64  `json:"uptime_seconds"`
	Hosts          int64  `json:"hosts"`
	HostsEnabled   int64  `json:"hosts_enabled"`
	Streams        int64  `json:"streams"`
	StreamsEnabled int64  `json:"streams_enabled"`
	Certificates   int64  `json:"certificates"`
	CertExpiring   int64  `json:"certs_expiring"`
	DdnsTasks      int64  `json:"ddns_tasks"`
	Tunnels        int64  `json:"tunnels"`
	TunnelsRunning int64  `json:"tunnels_running"`
}

func (s *Server) dashboardStats(c *echo.Context) error {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)

	stats := dashboardStats{
		MemoryAlloc:   mem.Alloc,
		Goroutines:    runtime.NumGoroutine(),
		UptimeSeconds: int64(time.Since(s.started).Seconds()),
	}
	s.db.Model(&model.GatewayHost{}).Count(&stats.Hosts)
	s.db.Model(&model.GatewayHost{}).Where("enabled = ?", true).Count(&stats.HostsEnabled)
	s.db.Model(&model.StreamForward{}).Count(&stats.Streams)
	s.db.Model(&model.StreamForward{}).Where("enabled = ?", true).Count(&stats.StreamsEnabled)
	s.db.Model(&model.Certificate{}).Count(&stats.Certificates)
	s.db.Model(&model.Certificate{}).Where("expires_at > ? AND expires_at < ?", time.Now(), time.Now().Add(30*24*time.Hour)).Count(&stats.CertExpiring)
	s.db.Model(&model.DdnsTask{}).Count(&stats.DdnsTasks)
	s.db.Model(&model.Tunnel{}).Count(&stats.Tunnels)
	s.db.Model(&model.Tunnel{}).Where("enabled = ?", true).Count(&stats.TunnelsRunning)
	return ok(c, stats)
}
