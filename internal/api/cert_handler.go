package api

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/labstack/echo/v5"
	"gorm.io/gorm"

	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/bus"
)

type certInput struct {
	Domains    string `json:"domains"`
	SourceType string `json:"source_type"`
	ProviderID *uint  `json:"provider_id"`
	AcmeEmail  string `json:"acme_email"`
	CertPEM    string `json:"cert_pem"`
	KeyPEM     string `json:"key_pem"`
}

type certView struct {
	model.Certificate
	CertPEM string `json:"cert_pem"`
	HasKey  bool   `json:"has_key"`
}

func (s *Server) listCertificates(c *echo.Context) error {
	var rows []model.Certificate
	if err := s.db.Order("id asc").Find(&rows).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "加载证书失败")
	}
	views := make([]certView, 0, len(rows))
	for _, row := range rows {
		views = append(views, s.certViewFor(row))
	}
	return ok(c, views)
}

// certViewFor reads the public certificate chain from disk so list responses
// keep exposing cert_pem without ever storing it in SQLite.
func (s *Server) certViewFor(row model.Certificate) certView {
	view := certView{Certificate: row}
	certPEM, _, err := s.certs.Store().Load(row.ID)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			s.log.Warn("read certificate files", "id", row.ID, "error", err)
		}
		return view
	}
	view.CertPEM = string(certPEM)
	view.HasKey = true
	return view
}

func (s *Server) createCertificate(c *echo.Context) error {
	var input certInput
	if err := c.Bind(&input); err != nil {
		return fail(c, http.StatusBadRequest, "请求体格式无效")
	}
	domains, err := normalizeCertDomains(input.Domains)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	source := input.SourceType
	if source != "acme" && source != "manual" {
		return fail(c, http.StatusBadRequest, "source_type 必须是 acme 或 manual")
	}

	row := model.Certificate{
		Domains:    strings.Join(domains, ","),
		SourceType: source,
		ProviderID: input.ProviderID,
		AcmeEmail:  strings.TrimSpace(input.AcmeEmail),
		LastStatus: "pending",
	}

	var certPEM, keyPEM string
	if source == "manual" {
		certPEM, keyPEM = strings.TrimSpace(input.CertPEM), strings.TrimSpace(input.KeyPEM)
		if certPEM == "" || keyPEM == "" {
			return fail(c, http.StatusBadRequest, "手动证书需要提供 cert_pem 与 key_pem")
		}
		leaf, err := validateCertificate(certPEM, keyPEM)
		if err != nil {
			return fail(c, http.StatusBadRequest, err.Error())
		}
		row.ExpiresAt = leaf.NotAfter
		row.LastStatus = "issued"
	} else {
		if len(domains) == 0 {
			return fail(c, http.StatusBadRequest, "至少需要一个域名")
		}
		if input.ProviderID == nil {
			return fail(c, http.StatusBadRequest, "ACME 证书需要选择 DNS 服务商")
		}
		var provider model.Provider
		if err := s.db.First(&provider, *input.ProviderID).Error; err != nil {
			return fail(c, http.StatusBadRequest, "DNS 服务商不存在")
		}
	}

	if err := s.db.Create(&row).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "创建证书失败")
	}
	if source == "manual" {
		if err := s.certs.Store().Save(row.ID, []byte(certPEM), []byte(keyPEM)); err != nil {
			s.log.Error("save certificate files", "id", row.ID, "error", err)
			_ = s.certs.Store().Remove(row.ID)
			_ = s.db.Delete(&model.Certificate{}, row.ID).Error
			return fail(c, http.StatusInternalServerError, "保存证书文件失败")
		}
		s.events.Publish(bus.TopicCertReload, nil)
		return created(c, certView{Certificate: row, CertPEM: certPEM, HasKey: true})
	}

	s.events.Publish(bus.TopicCertReload, nil)
	s.issueAsync(row.ID)
	return created(c, certView{Certificate: row})
}

func (s *Server) renewCertificate(c *echo.Context) error {
	id, err := parseID(c)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	var row model.Certificate
	if err := s.db.First(&row, id).Error; err != nil {
		return fail(c, http.StatusNotFound, "证书不存在")
	}
	if row.SourceType != "acme" {
		return fail(c, http.StatusBadRequest, "手动证书无法续期")
	}
	if err := s.db.Model(&row).Update("last_status", "pending").Error; err != nil {
		return fail(c, http.StatusInternalServerError, "更新证书失败")
	}
	s.issueAsync(id)
	return accepted(c, map[string]any{"id": id, "status": "pending"})
}

func (s *Server) deleteCertificate(c *echo.Context) error {
	id, err := parseID(c)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.GatewayHost{}).Where("cert_id = ?", id).Update("cert_id", nil).Error; err != nil {
			return err
		}
		return tx.Delete(&model.Certificate{}, id).Error
	}); err != nil {
		return fail(c, http.StatusInternalServerError, "删除证书失败")
	}
	if err := s.certs.Store().Remove(id); err != nil {
		s.log.Error("remove certificate files", "id", id, "error", err)
	}
	s.events.Publish(bus.TopicCertReload, nil)
	s.events.Publish(bus.TopicGatewayReload, nil)
	return ok(c, map[string]bool{"deleted": true})
}

func (s *Server) issueAsync(id uint) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		if err := s.certs.Issue(ctx, id); err != nil {
			s.log.Error("issue certificate", "id", id, "error", err)
		}
	}()
}

func normalizeCertDomains(raw string) ([]string, error) {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r' || r == ' ' || r == '\t'
	})
	out := make([]string, 0, len(parts))
	seen := map[string]struct{}{}
	for _, part := range parts {
		domain, err := normalizeDomain(part, true)
		if err != nil {
			return nil, err
		}
		if _, ok := seen[domain]; ok {
			continue
		}
		seen[domain] = struct{}{}
		out = append(out, domain)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("at least one 域名不能为空")
	}
	return out, nil
}

func validateCertificate(certPEM, keyPEM string) (*x509.Certificate, error) {
	pair, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
	if err != nil {
		return nil, fmt.Errorf("invalid certificate or private key: %w", err)
	}
	block, _ := pem.Decode([]byte(certPEM))
	if block == nil {
		return nil, fmt.Errorf("certificate PEM is empty")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse certificate: %w", err)
	}
	if len(pair.Certificate) == 0 {
		return nil, fmt.Errorf("certificate chain is empty")
	}
	return leaf, nil
}
