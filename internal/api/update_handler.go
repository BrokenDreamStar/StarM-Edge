package api

import (
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"
)

type updateApplyInput struct {
	Tag string `json:"tag"`
}

// checkUpdate reports the latest GitHub release and whether this build is
// older. GitHub failures are part of the payload, not an API failure: the
// browser needs to show "cannot reach GitHub" just like "up to date".
func (s *Server) checkUpdate(c *echo.Context) error {
	if s.updater == nil {
		return fail(c, http.StatusServiceUnavailable, "更新服务尚未就绪")
	}
	force := strings.EqualFold(c.QueryParam("force"), "1") ||
		strings.EqualFold(c.QueryParam("force"), "true")
	return ok(c, s.updater.Check(c.Request().Context(), force))
}

func (s *Server) updateStatus(c *echo.Context) error {
	if s.updater == nil {
		return fail(c, http.StatusServiceUnavailable, "更新服务尚未就绪")
	}
	return ok(c, s.updater.State())
}

// applyUpdate installs the release the browser currently sees. The response
// means "accepted", not "finished": progress is polled through updateStatus,
// and a successful install eventually restarts the process.
func (s *Server) applyUpdate(c *echo.Context) error {
	if s.updater == nil {
		return fail(c, http.StatusServiceUnavailable, "更新服务尚未就绪")
	}
	var input updateApplyInput
	if err := c.Bind(&input); err != nil {
		return fail(c, http.StatusBadRequest, "请求体格式无效")
	}
	if strings.TrimSpace(input.Tag) == "" {
		return fail(c, http.StatusBadRequest, "缺少目标版本号")
	}
	state, err := s.updater.Apply(input.Tag)
	if err != nil {
		s.log.Warn("update request rejected", "ip", c.RealIP(), "tag", input.Tag, "error", err)
		return fail(c, http.StatusConflict, err.Error())
	}
	return accepted(c, state)
}
