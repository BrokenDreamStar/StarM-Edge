package api

import (
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"

	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/bus"
)

type streamInput struct {
	Name       string `json:"name"`
	Enabled    *bool  `json:"enabled"`
	Protocol   string `json:"protocol"`
	ListenPort int    `json:"listen_port"`
	TargetAddr string `json:"target_addr"`
}

func (s *Server) listStreams(c *echo.Context) error {
	var rows []model.StreamForward
	if err := s.db.Order("id asc").Find(&rows).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "加载转发规则失败")
	}
	return ok(c, rows)
}

func (s *Server) createStream(c *echo.Context) error {
	var input streamInput
	if err := c.Bind(&input); err != nil {
		return fail(c, http.StatusBadRequest, "请求体格式无效")
	}
	row, err := applyStreamInput(model.StreamForward{Enabled: true}, input)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	if err := s.db.Create(&row).Error; err != nil {
		return fail(c, http.StatusConflict, "监听端口已被占用或数据库错误")
	}
	s.events.Publish(bus.TopicStreamReload, nil)
	return created(c, row)
}

func (s *Server) updateStream(c *echo.Context) error {
	id, err := parseID(c)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	var row model.StreamForward
	if err := s.db.First(&row, id).Error; err != nil {
		return fail(c, http.StatusNotFound, "转发规则不存在")
	}
	var input streamInput
	if err := c.Bind(&input); err != nil {
		return fail(c, http.StatusBadRequest, "请求体格式无效")
	}
	row, err = applyStreamInput(row, input)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	if err := s.db.Save(&row).Error; err != nil {
		return fail(c, http.StatusConflict, "监听端口已被占用或数据库错误")
	}
	s.events.Publish(bus.TopicStreamReload, nil)
	return ok(c, row)
}

func (s *Server) deleteStream(c *echo.Context) error {
	id, err := parseID(c)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	if err := s.db.Delete(&model.StreamForward{}, id).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "删除转发规则失败")
	}
	s.events.Publish(bus.TopicStreamReload, nil)
	return ok(c, map[string]bool{"deleted": true})
}

func (s *Server) toggleStream(c *echo.Context) error {
	id, err := parseID(c)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	var row model.StreamForward
	if err := s.db.First(&row, id).Error; err != nil {
		return fail(c, http.StatusNotFound, "转发规则不存在")
	}
	row.Enabled = !row.Enabled
	if err := s.db.Save(&row).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "切换转发规则状态失败")
	}
	s.events.Publish(bus.TopicStreamReload, nil)
	return ok(c, row)
}

func applyStreamInput(row model.StreamForward, input streamInput) (model.StreamForward, error) {
	if name := strings.TrimSpace(input.Name); name != "" {
		row.Name = name
	}
	if row.Name == "" {
		return row, fmtError("名称不能为空")
	}
	switch input.Protocol {
	case "tcp", "udp", "both":
		row.Protocol = input.Protocol
	default:
		return row, fmtError("协议必须是 tcp、udp 或 both")
	}
	if input.ListenPort < 1 || input.ListenPort > 65535 {
		return row, fmtError("监听端口必须在 1 到 65535 之间")
	}
	row.ListenPort = input.ListenPort
	target, err := normalizeTargetAddr(input.TargetAddr)
	if err != nil {
		return row, err
	}
	row.TargetAddr = target
	if input.Enabled != nil {
		row.Enabled = *input.Enabled
	}
	return row, nil
}
