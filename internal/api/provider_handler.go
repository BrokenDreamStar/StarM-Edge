package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/dnsprovider"
)

type providerInput struct {
	Name        string          `json:"name"`
	Vendor      string          `json:"vendor"`
	Credentials json.RawMessage `json:"credentials"`
}

type providerView struct {
	ID          uint           `json:"id"`
	Name        string         `json:"name"`
	Vendor      string         `json:"vendor"`
	Credentials map[string]any `json:"credentials"`
	CreatedAt   time.Time      `json:"created_at"`
	UpdatedAt   time.Time      `json:"updated_at"`
}

func (s *Server) listProviders(c *echo.Context) error {
	var rows []model.Provider
	if err := s.db.Order("id asc").Find(&rows).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "加载服务商失败")
	}
	views := make([]providerView, 0, len(rows))
	for _, row := range rows {
		views = append(views, s.providerView(row))
	}
	return ok(c, views)
}

func (s *Server) createProvider(c *echo.Context) error {
	var input providerInput
	if err := c.Bind(&input); err != nil {
		return fail(c, http.StatusBadRequest, "请求体格式无效")
	}
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" {
		return fail(c, http.StatusBadRequest, "名称不能为空")
	}
	input.Vendor = dnsprovider.Normalize(input.Vendor)
	plain, err := decodeJSONObject(input.Credentials)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	if _, err := dnsprovider.Parse(input.Vendor, plain); err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	sealed, err := s.cipher.Encrypt(plain)
	if err != nil {
		return fail(c, http.StatusInternalServerError, "加密凭据失败")
	}
	row := model.Provider{Name: input.Name, Vendor: input.Vendor, Credentials: sealed}
	if err := s.db.Create(&row).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "创建服务商失败")
	}
	return created(c, s.providerView(row))
}

func (s *Server) updateProvider(c *echo.Context) error {
	id, err := parseID(c)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	var row model.Provider
	if err := s.db.First(&row, id).Error; err != nil {
		return fail(c, http.StatusNotFound, "服务商不存在")
	}
	var input providerInput
	if err := c.Bind(&input); err != nil {
		return fail(c, http.StatusBadRequest, "请求体格式无效")
	}
	if name := strings.TrimSpace(input.Name); name != "" {
		row.Name = name
	}
	if vendor := dnsprovider.Normalize(input.Vendor); vendor != "" {
		row.Vendor = vendor
	}
	plain, err := decodeJSONObject(input.Credentials)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	if len(plain) > 0 {
		if _, err := dnsprovider.Parse(row.Vendor, plain); err != nil {
			return fail(c, http.StatusBadRequest, err.Error())
		}
		sealed, err := s.cipher.Encrypt(plain)
		if err != nil {
			return fail(c, http.StatusInternalServerError, "加密凭据失败")
		}
		row.Credentials = sealed
	} else {
		current, err := s.cipher.Decrypt(row.Credentials)
		if err != nil {
			return fail(c, http.StatusInternalServerError, "读取凭据失败")
		}
		if _, err := dnsprovider.Parse(row.Vendor, current); err != nil {
			return fail(c, http.StatusBadRequest, err.Error())
		}
	}
	if err := s.db.Save(&row).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "更新服务商失败")
	}
	return ok(c, s.providerView(row))
}

func (s *Server) deleteProvider(c *echo.Context) error {
	id, err := parseID(c)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	var refs int64
	if err := s.db.Model(&model.Certificate{}).Where("provider_id = ?", id).Count(&refs).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "检查引用关系失败")
	}
	if refs == 0 {
		if err := s.db.Model(&model.DdnsTask{}).Where("provider_id = ?", id).Count(&refs).Error; err != nil {
			return fail(c, http.StatusInternalServerError, "检查引用关系失败")
		}
	}
	if refs == 0 {
		var tunnels []model.Tunnel
		if err := s.db.Where("tunnel_type = ?", "cf_tunnel").Find(&tunnels).Error; err == nil {
			for _, tunnel := range tunnels {
				var cfg struct {
					ProviderID uint `json:"provider_id"`
				}
				if json.Unmarshal([]byte(tunnel.ServerCfg), &cfg) == nil && cfg.ProviderID == id {
					refs++
					break
				}
			}
		}
	}
	if refs > 0 {
		return fail(c, http.StatusConflict, "服务商仍被证书、DDNS 任务或隧道引用")
	}
	if err := s.db.Delete(&model.Provider{}, id).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "删除服务商失败")
	}
	return ok(c, map[string]bool{"deleted": true})
}

func (s *Server) providerView(row model.Provider) providerView {
	plain, err := s.cipher.Decrypt(row.Credentials)
	if err != nil {
		s.log.Warn("failed to decrypt provider credentials", "id", row.ID, "error", err)
		plain = nil
	}
	return providerView{
		ID:          row.ID,
		Name:        row.Name,
		Vendor:      row.Vendor,
		Credentials: maskCredentials(plain),
		CreatedAt:   row.CreatedAt,
		UpdatedAt:   row.UpdatedAt,
	}
}
