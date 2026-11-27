package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/bus"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/version"
)

const (
	backupFormat  = "starm-edge-backup"
	backupVersion = 1
)

// backupDocument is the portable, versioned representation of all business
// configuration. Administrator credentials and access policy are deliberately
// excluded so a restore can never lock the current operator out.
type backupDocument struct {
	Format       string                `json:"format"`
	Version      int                   `json:"version"`
	CreatedAt    time.Time             `json:"created_at"`
	AppVersion   string                `json:"app_version"`
	Providers    []backupProvider      `json:"providers"`
	Hosts        []model.GatewayHost   `json:"hosts"`
	Streams      []model.StreamForward `json:"streams"`
	Certificates []backupCertificate   `json:"certificates"`
	Ddns         []model.DdnsTask      `json:"ddns"`
	Tunnels      []model.Tunnel        `json:"tunnels"`
}

type backupProvider struct {
	ID          uint            `json:"id"`
	Name        string          `json:"name"`
	Vendor      string          `json:"vendor"`
	Credentials json.RawMessage `json:"credentials"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

type backupCertificate struct {
	ID         uint      `json:"id"`
	Domains    string    `json:"domains"`
	SourceType string    `json:"source_type"`
	ProviderID *uint     `json:"provider_id"`
	AcmeEmail  string    `json:"acme_email"`
	ExpiresAt  time.Time `json:"expires_at"`
	LastStatus string    `json:"last_status"`
	CertPEM    string    `json:"cert_pem"`
	KeyPEM     string    `json:"key_pem"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type backupCounts struct {
	Providers    int `json:"providers"`
	Hosts        int `json:"hosts"`
	Streams      int `json:"streams"`
	Certificates int `json:"certificates"`
	Ddns         int `json:"ddns"`
	Tunnels      int `json:"tunnels"`
}

type backupImportResult struct {
	Mode     string       `json:"mode"`
	Imported backupCounts `json:"imported"`
	Warnings []string     `json:"warnings,omitempty"`
}

type backupValidationError struct {
	message string
}

func (e *backupValidationError) Error() string { return e.message }

func backupInvalid(format string, args ...any) error {
	return &backupValidationError{message: fmt.Sprintf(format, args...)}
}

// exportBackup streams a JSON backup as an attachment. The response is the
// backup document itself rather than the usual API envelope, because it is
// meant to be saved to disk and restored later.
func (s *Server) exportBackup(c *echo.Context) error {
	s.backupMu.Lock()
	defer s.backupMu.Unlock()

	doc, err := s.buildBackup(c.Request().Context())
	if err != nil {
		s.log.Error("build configuration backup", "error", err)
		return fail(c, http.StatusInternalServerError, "生成备份失败，请查看服务日志")
	}
	payload, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		s.log.Error("encode configuration backup", "error", err)
		return fail(c, http.StatusInternalServerError, "生成备份失败，请查看服务日志")
	}
	s.log.Info("configuration backup exported",
		"ip", c.RealIP(),
		"providers", len(doc.Providers),
		"hosts", len(doc.Hosts),
		"streams", len(doc.Streams),
		"certificates", len(doc.Certificates),
		"ddns", len(doc.Ddns),
		"tunnels", len(doc.Tunnels))
	filename := "starm-edge-backup-" + time.Now().UTC().Format("20060102-150405") + ".json"
	header := c.Response().Header()
	header.Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	header.Set("Cache-Control", "no-store")
	return c.Blob(http.StatusOK, "application/json; charset=utf-8", payload)
}

func (s *Server) buildBackup(ctx context.Context) (*backupDocument, error) {
	doc := &backupDocument{
		Format:       backupFormat,
		Version:      backupVersion,
		CreatedAt:    time.Now().UTC(),
		AppVersion:   version.Version,
		Providers:    []backupProvider{},
		Hosts:        []model.GatewayHost{},
		Streams:      []model.StreamForward{},
		Certificates: []backupCertificate{},
		Ddns:         []model.DdnsTask{},
		Tunnels:      []model.Tunnel{},
	}

	var providers []model.Provider
	if err := s.db.WithContext(ctx).Order("id asc").Find(&providers).Error; err != nil {
		return nil, fmt.Errorf("load providers: %w", err)
	}
	for _, row := range providers {
		plain, err := s.cipher.Decrypt(row.Credentials)
		if err != nil {
			return nil, fmt.Errorf("decrypt provider %d: %w", row.ID, err)
		}
		doc.Providers = append(doc.Providers, backupProvider{
			ID:          row.ID,
			Name:        row.Name,
			Vendor:      row.Vendor,
			Credentials: json.RawMessage(plain),
			CreatedAt:   row.CreatedAt,
			UpdatedAt:   row.UpdatedAt,
		})
	}

	var hosts []model.GatewayHost
	if err := s.db.WithContext(ctx).Order("id asc").Find(&hosts).Error; err != nil {
		return nil, fmt.Errorf("load gateway hosts: %w", err)
	}
	doc.Hosts = append(doc.Hosts, hosts...)

	var streams []model.StreamForward
	if err := s.db.WithContext(ctx).Order("id asc").Find(&streams).Error; err != nil {
		return nil, fmt.Errorf("load streams: %w", err)
	}
	doc.Streams = append(doc.Streams, streams...)

	var certs []model.Certificate
	if err := s.db.WithContext(ctx).Order("id asc").Find(&certs).Error; err != nil {
		return nil, fmt.Errorf("load certificates: %w", err)
	}
	for _, row := range certs {
		certPEM, keyPEM, err := s.certs.Store().Load(row.ID)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("read certificate %d files: %w", row.ID, err)
		}
		doc.Certificates = append(doc.Certificates, backupCertificate{
			ID:         row.ID,
			Domains:    row.Domains,
			SourceType: row.SourceType,
			ProviderID: row.ProviderID,
			AcmeEmail:  row.AcmeEmail,
			ExpiresAt:  row.ExpiresAt,
			LastStatus: row.LastStatus,
			CertPEM:    string(certPEM),
			KeyPEM:     string(keyPEM),
			CreatedAt:  row.CreatedAt,
			UpdatedAt:  row.UpdatedAt,
		})
	}

	var tasks []model.DdnsTask
	if err := s.db.WithContext(ctx).Order("id asc").Find(&tasks).Error; err != nil {
		return nil, fmt.Errorf("load DDNS tasks: %w", err)
	}
	doc.Ddns = append(doc.Ddns, tasks...)

	var tunnels []model.Tunnel
	if err := s.db.WithContext(ctx).Order("id asc").Find(&tunnels).Error; err != nil {
		return nil, fmt.Errorf("load tunnels: %w", err)
	}
	doc.Tunnels = append(doc.Tunnels, tunnels...)

	return doc, nil
}

// importBackup restores a backup with either merge or replace semantics.
func (s *Server) importBackup(c *echo.Context) error {
	mode := strings.TrimSpace(c.QueryParam("mode"))
	if mode == "" {
		mode = "merge"
	}
	if mode != "merge" && mode != "replace" {
		return fail(c, http.StatusBadRequest, "导入方式必须是 merge 或 replace")
	}

	s.backupMu.Lock()
	defer s.backupMu.Unlock()

	body, err := io.ReadAll(c.Request().Body)
	if err != nil {
		return fail(c, http.StatusBadRequest, "读取备份文件失败")
	}
	if len(body) == 0 {
		return fail(c, http.StatusBadRequest, "备份文件为空")
	}

	var doc backupDocument
	if err := json.Unmarshal(body, &doc); err != nil {
		return fail(c, http.StatusBadRequest, "备份文件不是有效的 JSON")
	}
	if doc.Format != backupFormat {
		return fail(c, http.StatusBadRequest, "不是 StarM-Edge 备份文件")
	}
	if doc.Version != backupVersion {
		return fail(c, http.StatusBadRequest, fmt.Sprintf("不支持的备份格式版本：%d", doc.Version))
	}

	normalized, err := prepareBackup(doc)
	if err != nil {
		var invalid *backupValidationError
		if errors.As(err, &invalid) {
			return fail(c, http.StatusBadRequest, invalid.Error())
		}
		return fail(c, http.StatusBadRequest, "备份内容无效")
	}

	result, err := s.applyBackup(c.Request().Context(), mode, normalized)
	if err != nil {
		s.log.Error("apply configuration backup", "mode", mode, "error", err)
		return fail(c, http.StatusInternalServerError, "导入备份失败，请查看服务日志")
	}

	s.publishBackupChanges()
	s.log.Warn("configuration backup imported",
		"mode", mode,
		"providers", result.Imported.Providers,
		"hosts", result.Imported.Hosts,
		"streams", result.Imported.Streams,
		"certificates", result.Imported.Certificates,
		"ddns", result.Imported.Ddns,
		"tunnels", result.Imported.Tunnels,
		"ip", c.RealIP())
	return ok(c, result)
}

// prepareBackup validates every record before the database is touched. It
// normalizes domains and targets and rejects dangling references, duplicate
// natural keys and malformed certificate material.

func (s *Server) publishBackupChanges() {
	s.events.Publish(bus.TopicGatewayReload, nil)
	s.events.Publish(bus.TopicStreamReload, nil)
	s.events.Publish(bus.TopicCertReload, nil)
	s.events.Publish(bus.TopicTunnelReload, nil)
	s.events.Publish(bus.TopicDdnsSync, uint(0))
	for _, resource := range []string{"providers", "hosts", "streams", "certs", "ddns", "tunnels"} {
		s.events.Publish(bus.TopicResourceChanged, bus.ResourceChange{Resource: resource})
	}
}
