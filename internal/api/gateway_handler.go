package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/bus"
	"github.com/labstack/echo/v5"
)

type hostInput struct {
	Enabled       *bool  `json:"enabled"`
	Domain        string `json:"domain"`
	RouteType     string `json:"route_type"`
	Target        string `json:"target"`
	StaticSPA     bool   `json:"static_spa"`
	CompressGzip  *bool  `json:"compress_gzip"`
	EnableTLS     *bool  `json:"enable_tls"`
	ForceHTTPS    *bool  `json:"force_https"`
	CertID        *uint  `json:"cert_id"`
	SkipTLSVerify *bool  `json:"skip_tls_verify"`
	CustomHeaders string `json:"custom_headers"`
}

type hostView struct {
	model.GatewayHost
	CertDomain    string     `json:"cert_domain,omitempty"`
	CertExpiresAt *time.Time `json:"cert_expires_at,omitempty"`
}

func (s *Server) listHosts(c *echo.Context) error {
	var rows []model.GatewayHost
	if err := s.db.Order("id asc").Find(&rows).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "加载网关主机失败")
	}
	views := make([]hostView, 0, len(rows))
	for _, row := range rows {
		views = append(views, s.hostView(row))
	}
	return ok(c, views)
}

func (s *Server) createHost(c *echo.Context) error {
	var input hostInput
	if err := c.Bind(&input); err != nil {
		return fail(c, http.StatusBadRequest, "请求体格式无效")
	}
	row, err := s.applyHostInput(model.GatewayHost{
		Enabled:       true,
		CompressGzip:  true,
		EnableTLS:     true,
		ForceHTTPS:    true,
		SkipTLSVerify: true,
	}, input)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	if err := s.db.Create(&row).Error; err != nil {
		return fail(c, http.StatusConflict, "域名已存在或数据库错误")
	}
	s.publishGateway()
	return created(c, s.hostView(row))
}

func (s *Server) updateHost(c *echo.Context) error {
	id, err := parseID(c)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	var row model.GatewayHost
	if err := s.db.First(&row, id).Error; err != nil {
		return fail(c, http.StatusNotFound, "网关主机不存在")
	}
	var input hostInput
	if err := c.Bind(&input); err != nil {
		return fail(c, http.StatusBadRequest, "请求体格式无效")
	}
	row, err = s.applyHostInput(row, input)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	if err := s.db.Save(&row).Error; err != nil {
		return fail(c, http.StatusConflict, "域名已存在或数据库错误")
	}
	s.publishGateway()
	return ok(c, s.hostView(row))
}

func (s *Server) deleteHost(c *echo.Context) error {
	id, err := parseID(c)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	if err := s.db.Delete(&model.GatewayHost{}, id).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "删除网关主机失败")
	}
	s.publishGateway()
	return ok(c, map[string]bool{"deleted": true})
}

func (s *Server) toggleHost(c *echo.Context) error {
	id, err := parseID(c)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	var row model.GatewayHost
	if err := s.db.First(&row, id).Error; err != nil {
		return fail(c, http.StatusNotFound, "网关主机不存在")
	}
	row.Enabled = !row.Enabled
	if err := s.db.Save(&row).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "切换网关主机状态失败")
	}
	s.publishGateway()
	return ok(c, s.hostView(row))
}

func (s *Server) applyHostInput(row model.GatewayHost, input hostInput) (model.GatewayHost, error) {
	domain, err := normalizeDomain(input.Domain, false)
	if err != nil {
		return row, err
	}
	row.Domain = domain
	if input.RouteType != "reverse_proxy" && input.RouteType != "static_site" {
		return row, fmtError("路由类型必须是 reverse_proxy 或 static_site")
	}
	row.RouteType = input.RouteType
	if input.RouteType == "reverse_proxy" {
		target, err := normalizeTarget(input.Target)
		if err != nil {
			return row, err
		}
		row.Target = target
	} else {
		if strings.TrimSpace(input.Target) == "" {
			return row, fmtError("静态站点根目录不能为空")
		}
		row.Target = strings.TrimSpace(input.Target)
	}
	row.StaticSPA = input.StaticSPA
	if input.Enabled != nil {
		row.Enabled = *input.Enabled
	}
	if input.CompressGzip != nil {
		row.CompressGzip = *input.CompressGzip
	}
	if input.EnableTLS != nil {
		row.EnableTLS = *input.EnableTLS
	}
	if input.ForceHTTPS != nil {
		row.ForceHTTPS = *input.ForceHTTPS
	}
	if input.SkipTLSVerify != nil {
		row.SkipTLSVerify = *input.SkipTLSVerify
	}
	if input.CustomHeaders != "" {
		var headers map[string]string
		if err := json.Unmarshal([]byte(input.CustomHeaders), &headers); err != nil {
			return row, fmtError("自定义请求头必须是字符串键值 JSON 对象")
		}
		row.CustomHeaders = input.CustomHeaders
	} else {
		row.CustomHeaders = ""
	}
	if input.CertID != nil {
		var cert model.Certificate
		if err := s.db.First(&cert, *input.CertID).Error; err != nil {
			return row, fmtError("证书不存在")
		}
		row.CertID = input.CertID
	} else {
		row.CertID = nil
	}
	return row, nil
}

func (s *Server) hostView(row model.GatewayHost) hostView {
	view := hostView{GatewayHost: row}
	if row.CertID != nil {
		var cert model.Certificate
		if err := s.db.First(&cert, *row.CertID).Error; err == nil {
			view.CertDomain = cert.Domains
			expires := cert.ExpiresAt
			view.CertExpiresAt = &expires
			return view
		}
	}
	if domain, expires, matched := s.certs.Match(row.Domain); matched {
		view.CertDomain = domain
		view.CertExpiresAt = &expires
	}
	return view
}

func (s *Server) publishGateway() {
	s.events.Publish(bus.TopicGatewayReload, nil)
	s.events.Publish(bus.TopicCertReload, nil)
}

func fmtError(message string) error {
	return &gatewayInputError{message: message}
}

type gatewayInputError struct {
	message string
}

func (e *gatewayInputError) Error() string { return e.message }
