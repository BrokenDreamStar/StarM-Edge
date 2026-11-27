package api

import (
	"net/http"
	"net/netip"

	"github.com/labstack/echo/v5"

	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
	adminconsole "github.com/BrokenDreamStar/StarM-Edge/internal/service/admin"
)

type securitySettingsResponse struct {
	model.SecuritySettings
	CurrentIP          string             `json:"current_ip"`
	CurrentIPAllowed   bool               `json:"current_ip_allowed"`
	RuntimeAllowPublic bool               `json:"runtime_allow_public"`
	Admin              adminconsole.State `json:"admin"`
}

type adminPortInput struct {
	Port int `json:"port"`
}

func (s *Server) getSecuritySettings(c *echo.Context) error {
	return ok(c, s.securityResponse(c, s.security.Get()))
}

func (s *Server) updateSecuritySettings(c *echo.Context) error {
	var settings model.SecuritySettings
	if err := c.Bind(&settings); err != nil {
		return fail(c, http.StatusBadRequest, "请求体格式无效")
	}
	if err := model.ValidateSecuritySettings(&settings); err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	if err := s.security.Set(s.db, settings); err != nil {
		s.log.Error("update security settings", "error", err)
		return fail(c, http.StatusInternalServerError, "保存安全策略失败")
	}
	s.log.Warn("security settings updated",
		"ip", c.RealIP(),
		"allow_public_admin", settings.AllowPublicAdmin,
		"token_ttl_minutes", settings.TokenTTLMinutes,
		"allowed_cidrs", len(settings.AllowedCIDRs),
		"login_max_attempts", settings.LoginMaxAttempts,
		"login_lock_minutes", settings.LoginLockMinutes)
	return ok(c, s.securityResponse(c, settings))
}

func (s *Server) securityResponse(c *echo.Context, settings model.SecuritySettings) securitySettingsResponse {
	ip := c.RealIP()
	allowed := false
	if addr, err := netip.ParseAddr(ip); err == nil {
		allowed = s.security.Allows(addr)
	}
	adminState := adminconsole.State{}
	if s.adminCtl != nil {
		adminState = s.adminCtl.State()
	}
	return securitySettingsResponse{
		SecuritySettings:   settings,
		CurrentIP:          ip,
		CurrentIPAllowed:   allowed,
		RuntimeAllowPublic: s.security.RuntimeAllowPublic(),
		Admin:              adminState,
	}
}

// updateAdminPort rebinds the management console listener and persists the new
// port. The response is written over the existing connection, so the caller
// receives the new address even though new connections must use the new port.
func (s *Server) updateAdminPort(c *echo.Context) error {
	if s.adminCtl == nil {
		return fail(c, http.StatusServiceUnavailable, "管理控制台监听尚未就绪")
	}

	var input adminPortInput
	if err := c.Bind(&input); err != nil {
		return fail(c, http.StatusBadRequest, "请求体格式无效")
	}
	if err := model.ValidateAdminListenPort(input.Port); err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}

	previous := s.adminCtl.State()
	state, err := s.adminCtl.ChangePort(input.Port)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	if !previous.Enabled || previous.Port != state.Port {
		s.log.Warn("admin listen port updated", "ip", c.RealIP(), "from", previous.Port, "to", state.Port)
	}
	return ok(c, state)
}
