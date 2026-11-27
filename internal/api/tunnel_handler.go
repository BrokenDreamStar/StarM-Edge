package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/bus"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/dnsprovider"
)

type tunnelInput struct {
	Name       string          `json:"name"`
	Enabled    *bool           `json:"enabled"`
	TunnelType string          `json:"tunnel_type"`
	ServerCfg  json.RawMessage `json:"server_cfg"`
	ProxiesCfg json.RawMessage `json:"proxies_cfg"`
}

type tunnelView struct {
	ID         uint            `json:"id"`
	Name       string          `json:"name"`
	Enabled    bool            `json:"enabled"`
	TunnelType string          `json:"tunnel_type"`
	ServerCfg  json.RawMessage `json:"server_cfg"`
	ProxiesCfg json.RawMessage `json:"proxies_cfg"`
	Status     string          `json:"status"`
	CreatedAt  time.Time       `json:"created_at"`
	UpdatedAt  time.Time       `json:"updated_at"`
}

type frpTunnelServer struct {
	ServerAddr string `json:"server_addr"`
	ServerPort int    `json:"server_port"`
}

type cfTunnelServer struct {
	ProviderID uint   `json:"provider_id"`
	AccountID  string `json:"account_id"`
	TunnelID   string `json:"tunnel_id"`
}

func (s *Server) listTunnels(c *echo.Context) error {
	var rows []model.Tunnel
	if err := s.db.Order("id asc").Find(&rows).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "加载隧道失败")
	}
	views := make([]tunnelView, 0, len(rows))
	for _, row := range rows {
		views = append(views, viewTunnel(row))
	}
	return ok(c, views)
}

func (s *Server) createTunnel(c *echo.Context) error {
	var input tunnelInput
	if err := c.Bind(&input); err != nil {
		return fail(c, http.StatusBadRequest, "请求体格式无效")
	}
	row, err := s.applyTunnelInput(model.Tunnel{Enabled: true, Status: "stopped"}, input)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	if err := s.db.Create(&row).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "创建隧道失败")
	}
	if row.Enabled {
		s.events.Publish(bus.TopicTunnelReload, nil)
	}
	return created(c, viewTunnel(row))
}

func (s *Server) updateTunnel(c *echo.Context) error {
	id, err := parseID(c)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	var row model.Tunnel
	if err := s.db.First(&row, id).Error; err != nil {
		return fail(c, http.StatusNotFound, "隧道不存在")
	}
	var input tunnelInput
	if err := c.Bind(&input); err != nil {
		return fail(c, http.StatusBadRequest, "请求体格式无效")
	}
	row, err = s.applyTunnelInput(row, input)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	row.Status = "stopped"
	if err := s.db.Save(&row).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "更新隧道失败")
	}
	s.events.Publish(bus.TopicTunnelReload, nil)
	return ok(c, viewTunnel(row))
}

func (s *Server) deleteTunnel(c *echo.Context) error {
	id, err := parseID(c)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	if err := s.db.Delete(&model.Tunnel{}, id).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "删除隧道失败")
	}
	s.events.Publish(bus.TopicTunnelReload, nil)
	return ok(c, map[string]bool{"deleted": true})
}

func (s *Server) toggleTunnel(c *echo.Context) error {
	id, err := parseID(c)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	var row model.Tunnel
	if err := s.db.First(&row, id).Error; err != nil {
		return fail(c, http.StatusNotFound, "隧道不存在")
	}
	row.Enabled = !row.Enabled
	if row.Enabled {
		row.Status = "starting"
	} else {
		row.Status = "stopped"
	}
	if err := s.db.Save(&row).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "切换隧道状态失败")
	}
	s.events.Publish(bus.TopicTunnelReload, nil)
	return ok(c, viewTunnel(row))
}

func (s *Server) applyTunnelInput(row model.Tunnel, input tunnelInput) (model.Tunnel, error) {
	if name := strings.TrimSpace(input.Name); name != "" {
		row.Name = name
	}
	if row.Name == "" {
		return row, fmtError("名称不能为空")
	}
	if input.TunnelType != "frp" && input.TunnelType != "cf_tunnel" {
		return row, fmtError("隧道类型必须是 frp 或 cf_tunnel")
	}
	row.TunnelType = input.TunnelType
	if len(input.ServerCfg) == 0 {
		return row, fmtError("server_cfg 不能为空")
	}
	if !json.Valid(input.ServerCfg) {
		return row, fmtError("server_cfg 必须是合法 JSON")
	}
	if len(input.ProxiesCfg) == 0 {
		input.ProxiesCfg = json.RawMessage("[]")
	}
	if !json.Valid(input.ProxiesCfg) {
		return row, fmtError("proxies_cfg 必须是合法 JSON")
	}

	switch input.TunnelType {
	case "frp":
		var server frpTunnelServer
		if err := json.Unmarshal(input.ServerCfg, &server); err != nil || server.ServerAddr == "" {
			return row, fmtError("FRP 配置需要 server_addr")
		}
		if server.ServerPort < 0 || server.ServerPort > 65535 {
			return row, fmtError("FRP 服务端端口必须在 1 到 65535 之间")
		}
		var proxies []map[string]any
		if err := json.Unmarshal(input.ProxiesCfg, &proxies); err != nil {
			return row, fmtError("FRP 代理配置必须是 JSON 数组")
		}
		allowed := map[string]bool{"tcp": true, "udp": true, "http": true, "https": true, "stcp": true}
		for _, proxy := range proxies {
			name, _ := proxy["name"].(string)
			proxyType, _ := proxy["type"].(string)
			if strings.TrimSpace(name) == "" || !allowed[proxyType] {
				return row, fmtError("每个 FRP 代理都需要名称和有效类型（tcp、udp、http、https、stcp）")
			}
			localPort, _ := proxy["localPort"].(float64)
			if localPort < 1 || localPort > 65535 {
				return row, fmtError("每个 FRP 代理的本地端口必须在 1 到 65535 之间")
			}
			if proxyType == "tcp" || proxyType == "udp" {
				remotePort, _ := proxy["remotePort"].(float64)
				if remotePort < 1 || remotePort > 65535 {
					return row, fmtError("TCP/UDP FRP 代理的远程端口必须在 1 到 65535 之间")
				}
			}
		}
	case "cf_tunnel":
		var server cfTunnelServer
		if err := json.Unmarshal(input.ServerCfg, &server); err != nil || server.AccountID == "" || server.TunnelID == "" {
			return row, fmtError("Cloudflare 配置需要 account_id 与 tunnel_id")
		}
		if server.ProviderID == 0 {
			return row, fmtError("Cloudflare 配置需要 provider_id")
		}
		var provider model.Provider
		if err := s.db.First(&provider, server.ProviderID).Error; err != nil {
			return row, fmtError("Cloudflare 服务商不存在")
		}
		if dnsprovider.Normalize(provider.Vendor) != "cloudflare" {
			return row, fmtError("Cloudflare 隧道需要使用 Cloudflare 服务商")
		}
		var ingress []map[string]any
		if err := json.Unmarshal(input.ProxiesCfg, &ingress); err != nil {
			return row, fmtError("Cloudflare 入口配置必须是 JSON 数组")
		}
		for _, rule := range ingress {
			hostname, _ := rule["hostname"].(string)
			service, _ := rule["service"].(string)
			if strings.TrimSpace(hostname) == "" || strings.TrimSpace(service) == "" {
				return row, fmtError("每条 Cloudflare 入口都需要主机名和服务地址")
			}
		}
	}
	row.ServerCfg = string(input.ServerCfg)
	row.ProxiesCfg = string(input.ProxiesCfg)
	if input.Enabled != nil {
		row.Enabled = *input.Enabled
	}
	return row, nil
}

func viewTunnel(row model.Tunnel) tunnelView {
	server := json.RawMessage(row.ServerCfg)
	if !json.Valid(server) {
		server = json.RawMessage("{}")
	}
	proxies := json.RawMessage(row.ProxiesCfg)
	if !json.Valid(proxies) {
		proxies = json.RawMessage("[]")
	}
	return tunnelView{
		ID:         row.ID,
		Name:       row.Name,
		Enabled:    row.Enabled,
		TunnelType: row.TunnelType,
		ServerCfg:  server,
		ProxiesCfg: proxies,
		Status:     row.Status,
		CreatedAt:  row.CreatedAt,
		UpdatedAt:  row.UpdatedAt,
	}
}
