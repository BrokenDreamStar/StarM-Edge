package api

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/labstack/echo/v5"

	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/bus"
)

type ddnsInput struct {
	Name       string `json:"name"`
	Enabled    *bool  `json:"enabled"`
	ProviderID uint   `json:"provider_id"`
	Domain     string `json:"domain"`
	IPVersion  string `json:"ip_version"`
	IPSource   string `json:"ip_source"`
	SourceVal  string `json:"source_val"`
}

func (s *Server) listDdns(c *echo.Context) error {
	var rows []model.DdnsTask
	if err := s.db.Order("id asc").Find(&rows).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "加载 DDNS 任务失败")
	}
	return ok(c, rows)
}

func (s *Server) createDdns(c *echo.Context) error {
	var input ddnsInput
	if err := c.Bind(&input); err != nil {
		return fail(c, http.StatusBadRequest, "请求体格式无效")
	}
	row, err := s.applyDdnsInput(model.DdnsTask{Enabled: true}, input)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	if err := s.db.Create(&row).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "创建 DDNS 任务失败")
	}
	if row.Enabled {
		s.events.Publish(bus.TopicDdnsSync, row.ID)
	}
	return created(c, row)
}

func (s *Server) updateDdns(c *echo.Context) error {
	id, err := parseID(c)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	var row model.DdnsTask
	if err := s.db.First(&row, id).Error; err != nil {
		return fail(c, http.StatusNotFound, "DDNS 任务不存在")
	}
	var input ddnsInput
	if err := c.Bind(&input); err != nil {
		return fail(c, http.StatusBadRequest, "请求体格式无效")
	}
	row, err = s.applyDdnsInput(row, input)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	if err := s.db.Save(&row).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "更新 DDNS 任务失败")
	}
	if row.Enabled {
		s.events.Publish(bus.TopicDdnsSync, row.ID)
	}
	return ok(c, row)
}

func (s *Server) deleteDdns(c *echo.Context) error {
	id, err := parseID(c)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	if err := s.db.Delete(&model.DdnsTask{}, id).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "删除 DDNS 任务失败")
	}
	return ok(c, map[string]bool{"deleted": true})
}

func (s *Server) syncDdns(c *echo.Context) error {
	id, err := parseID(c)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	var row model.DdnsTask
	if err := s.db.First(&row, id).Error; err != nil {
		return fail(c, http.StatusNotFound, "DDNS 任务不存在")
	}
	s.events.Publish(bus.TopicDdnsSync, id)
	return accepted(c, map[string]any{"id": id, "status": "syncing"})
}

func (s *Server) applyDdnsInput(row model.DdnsTask, input ddnsInput) (model.DdnsTask, error) {
	if name := strings.TrimSpace(input.Name); name != "" {
		row.Name = name
	}
	if row.Name == "" {
		return row, fmtError("名称不能为空")
	}
	domain, err := normalizeDomain(input.Domain, true)
	if err != nil {
		return row, err
	}
	row.Domain = domain
	if input.IPVersion != "ipv4" && input.IPVersion != "ipv6" {
		return row, fmtError("IP 版本必须是 ipv4 或 ipv6")
	}
	row.IPVersion = input.IPVersion
	if input.IPSource != "api" && input.IPSource != "interface" {
		return row, fmtError("IP 来源必须是 api 或 interface")
	}
	row.IPSource = input.IPSource
	sourceVal := strings.TrimSpace(input.SourceVal)
	if input.IPSource == "api" {
		parsed, err := url.Parse(sourceVal)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			return row, fmtError("IP 来源为 api 时必须提供 HTTP URL")
		}
		if parsed.Scheme != "http" && parsed.Scheme != "https" {
			return row, fmtError("IP 查询地址必须使用 http 或 https")
		}
	}
	row.SourceVal = sourceVal
	if input.ProviderID == 0 {
		return row, fmtError("provider_id 不能为空")
	}
	var provider model.Provider
	if err := s.db.First(&provider, input.ProviderID).Error; err != nil {
		return row, fmtError("服务商不存在")
	}
	row.ProviderID = input.ProviderID
	if input.Enabled != nil {
		row.Enabled = *input.Enabled
	}
	return row, nil
}
