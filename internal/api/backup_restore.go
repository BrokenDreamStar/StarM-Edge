package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/dnsprovider"
	certmanager "github.com/BrokenDreamStar/StarM-Edge/internal/service/cert"
)

// prepareBackup validates every record before the database is touched. It
// normalizes domains and targets and rejects dangling references, duplicate
// natural keys and malformed certificate material.
func prepareBackup(doc backupDocument) (*backupDocument, error) {
	providerIDs := make(map[uint]backupProvider, len(doc.Providers))
	providerNames := make(map[string]struct{}, len(doc.Providers))
	for i := range doc.Providers {
		row := &doc.Providers[i]
		if row.ID == 0 {
			return nil, backupInvalid("第 %d 个服务商缺少 ID", i+1)
		}
		if _, exists := providerIDs[row.ID]; exists {
			return nil, backupInvalid("服务商 ID %d 重复", row.ID)
		}
		row.Name = strings.TrimSpace(row.Name)
		if row.Name == "" {
			return nil, backupInvalid("第 %d 个服务商缺少名称", i+1)
		}
		if _, exists := providerNames[row.Name]; exists {
			return nil, backupInvalid("服务商名称 %q 重复", row.Name)
		}
		row.Vendor = dnsprovider.Normalize(row.Vendor)
		plain, err := decodeJSONObject(row.Credentials)
		if err != nil {
			return nil, backupInvalid("服务商 %q 的凭据无效：%v", row.Name, err)
		}
		if _, err := dnsprovider.Parse(row.Vendor, plain); err != nil {
			return nil, backupInvalid("服务商 %q 的凭据无效：%v", row.Name, err)
		}
		row.Credentials = plain
		providerNames[row.Name] = struct{}{}
		providerIDs[row.ID] = *row
	}

	certIDs := make(map[uint]struct{}, len(doc.Certificates))
	certDomains := make(map[string]struct{}, len(doc.Certificates))
	for i := range doc.Certificates {
		row := &doc.Certificates[i]
		if row.ID == 0 {
			return nil, backupInvalid("第 %d 张证书缺少 ID", i+1)
		}
		if _, exists := certIDs[row.ID]; exists {
			return nil, backupInvalid("证书 ID %d 重复", row.ID)
		}
		domains, err := normalizeCertDomains(row.Domains)
		if err != nil {
			return nil, backupInvalid("第 %d 张证书的域名无效：%v", i+1, err)
		}
		sort.Strings(domains)
		row.Domains = strings.Join(domains, ",")
		if _, exists := certDomains[row.Domains]; exists {
			return nil, backupInvalid("证书域名 %q 重复", row.Domains)
		}
		certDomains[row.Domains] = struct{}{}
		row.CertPEM = strings.TrimSpace(row.CertPEM)
		row.KeyPEM = strings.TrimSpace(row.KeyPEM)
		if (row.CertPEM == "") != (row.KeyPEM == "") {
			return nil, backupInvalid("证书 %q 的证书链与私钥必须同时提供", row.Domains)
		}
		if row.ProviderID != nil {
			if _, exists := providerIDs[*row.ProviderID]; !exists {
				return nil, backupInvalid("证书 %q 引用了不存在的服务商", row.Domains)
			}
		}
		switch row.SourceType {
		case "manual":
			if row.CertPEM == "" {
				return nil, backupInvalid("手动证书 %q 缺少证书文件", row.Domains)
			}
			leaf, err := validateCertificate(row.CertPEM, row.KeyPEM)
			if err != nil {
				return nil, backupInvalid("证书 %q 无效：%v", row.Domains, err)
			}
			row.ExpiresAt = leaf.NotAfter
			row.LastStatus = "issued"
		case "acme":
			if row.ProviderID == nil {
				return nil, backupInvalid("ACME 证书 %q 需要选择服务商", row.Domains)
			}
			if row.CertPEM != "" {
				leaf, err := validateCertificate(row.CertPEM, row.KeyPEM)
				if err != nil {
					return nil, backupInvalid("证书 %q 无效：%v", row.Domains, err)
				}
				row.ExpiresAt = leaf.NotAfter
				if row.LastStatus == "" || row.LastStatus == "pending" {
					row.LastStatus = "issued"
				}
			} else if row.LastStatus == "" || row.LastStatus == "issued" {
				row.LastStatus = "pending"
			}
		default:
			return nil, backupInvalid("证书 %q 的来源类型必须是 acme 或 manual", row.Domains)
		}
		if row.LastStatus == "" {
			row.LastStatus = "pending"
		}
		certIDs[row.ID] = struct{}{}
	}

	hostIDs := make(map[uint]struct{}, len(doc.Hosts))
	hostDomains := make(map[string]struct{}, len(doc.Hosts))
	for i := range doc.Hosts {
		row := &doc.Hosts[i]
		if row.ID == 0 {
			return nil, backupInvalid("第 %d 个站点缺少 ID", i+1)
		}
		if _, exists := hostIDs[row.ID]; exists {
			return nil, backupInvalid("站点 ID %d 重复", row.ID)
		}
		hostIDs[row.ID] = struct{}{}
		domain, err := normalizeDomain(row.Domain, false)
		if err != nil {
			return nil, backupInvalid("第 %d 个站点的域名无效：%v", i+1, err)
		}
		row.Domain = domain
		if _, exists := hostDomains[domain]; exists {
			return nil, backupInvalid("站点域名 %q 重复", domain)
		}
		hostDomains[domain] = struct{}{}
		switch row.RouteType {
		case "reverse_proxy":
			target, err := normalizeTarget(row.Target)
			if err != nil {
				return nil, backupInvalid("站点 %q 的目标无效：%v", domain, err)
			}
			row.Target = target
		case "static_site":
			row.Target = strings.TrimSpace(row.Target)
			if row.Target == "" {
				return nil, backupInvalid("站点 %q 的静态目录不能为空", domain)
			}
		default:
			return nil, backupInvalid("站点 %q 的路由类型必须是 reverse_proxy 或 static_site", domain)
		}
		if row.CertID != nil {
			if _, exists := certIDs[*row.CertID]; !exists {
				return nil, backupInvalid("站点 %q 引用了不存在的证书", domain)
			}
		}
		if row.CustomHeaders != "" {
			var headers map[string]string
			if err := json.Unmarshal([]byte(row.CustomHeaders), &headers); err != nil {
				return nil, backupInvalid("站点 %q 的自定义请求头必须是字符串键值 JSON 对象", domain)
			}
		}
	}

	streamIDs := make(map[uint]struct{}, len(doc.Streams))
	streamPorts := make(map[int]struct{}, len(doc.Streams))
	for i := range doc.Streams {
		row := &doc.Streams[i]
		if row.ID == 0 {
			return nil, backupInvalid("第 %d 条端口转发缺少 ID", i+1)
		}
		if _, exists := streamIDs[row.ID]; exists {
			return nil, backupInvalid("端口转发 ID %d 重复", row.ID)
		}
		streamIDs[row.ID] = struct{}{}
		row.Name = strings.TrimSpace(row.Name)
		if row.Name == "" {
			return nil, backupInvalid("第 %d 条端口转发缺少名称", i+1)
		}
		switch row.Protocol {
		case "tcp", "udp", "both":
		default:
			return nil, backupInvalid("端口转发 %q 的协议必须是 tcp、udp 或 both", row.Name)
		}
		if row.ListenPort < 1 || row.ListenPort > 65535 {
			return nil, backupInvalid("端口转发 %q 的监听端口必须在 1 到 65535 之间", row.Name)
		}
		if _, exists := streamPorts[row.ListenPort]; exists {
			return nil, backupInvalid("监听端口 %d 重复", row.ListenPort)
		}
		streamPorts[row.ListenPort] = struct{}{}
		target, err := normalizeTargetAddr(row.TargetAddr)
		if err != nil {
			return nil, backupInvalid("端口转发 %q 的目标无效：%v", row.Name, err)
		}
		row.TargetAddr = target
	}

	ddnsIDs := make(map[uint]struct{}, len(doc.Ddns))
	ddnsKeys := make(map[string]struct{}, len(doc.Ddns))
	for i := range doc.Ddns {
		row := &doc.Ddns[i]
		if row.ID == 0 {
			return nil, backupInvalid("第 %d 个 DDNS 任务缺少 ID", i+1)
		}
		if _, exists := ddnsIDs[row.ID]; exists {
			return nil, backupInvalid("DDNS 任务 ID %d 重复", row.ID)
		}
		ddnsIDs[row.ID] = struct{}{}
		row.Name = strings.TrimSpace(row.Name)
		if row.Name == "" {
			return nil, backupInvalid("第 %d 个 DDNS 任务缺少名称", i+1)
		}
		domain, err := normalizeDomain(row.Domain, true)
		if err != nil {
			return nil, backupInvalid("DDNS 任务 %q 的域名无效：%v", row.Name, err)
		}
		row.Domain = domain
		if row.IPVersion != "ipv4" && row.IPVersion != "ipv6" {
			return nil, backupInvalid("DDNS 任务 %q 的 IP 版本必须是 ipv4 或 ipv6", row.Name)
		}
		if row.IPSource != "api" && row.IPSource != "interface" {
			return nil, backupInvalid("DDNS 任务 %q 的 IP 来源必须是 api 或 interface", row.Name)
		}
		row.SourceVal = strings.TrimSpace(row.SourceVal)
		if row.IPSource == "api" {
			parsed, err := url.Parse(row.SourceVal)
			if err != nil || parsed.Scheme == "" || parsed.Host == "" {
				return nil, backupInvalid("DDNS 任务 %q 的查询地址必须是完整 HTTP URL", row.Name)
			}
			if parsed.Scheme != "http" && parsed.Scheme != "https" {
				return nil, backupInvalid("DDNS 任务 %q 的查询地址必须使用 http 或 https", row.Name)
			}
		}
		if row.ProviderID == 0 {
			return nil, backupInvalid("DDNS 任务 %q 缺少服务商", row.Name)
		}
		if _, exists := providerIDs[row.ProviderID]; !exists {
			return nil, backupInvalid("DDNS 任务 %q 引用了不存在的服务商", row.Name)
		}
		key := row.Domain + "|" + row.IPVersion
		if _, exists := ddnsKeys[key]; exists {
			return nil, backupInvalid("DDNS 任务 %q（%s）重复", row.Domain, row.IPVersion)
		}
		ddnsKeys[key] = struct{}{}
	}

	tunnelIDs := make(map[uint]struct{}, len(doc.Tunnels))
	tunnelKeys := make(map[string]struct{}, len(doc.Tunnels))
	for i := range doc.Tunnels {
		row := &doc.Tunnels[i]
		if row.ID == 0 {
			return nil, backupInvalid("第 %d 个隧道缺少 ID", i+1)
		}
		if _, exists := tunnelIDs[row.ID]; exists {
			return nil, backupInvalid("隧道 ID %d 重复", row.ID)
		}
		tunnelIDs[row.ID] = struct{}{}
		row.Name = strings.TrimSpace(row.Name)
		if row.Name == "" {
			return nil, backupInvalid("第 %d 个隧道缺少名称", i+1)
		}
		if row.TunnelType != "frp" && row.TunnelType != "cf_tunnel" {
			return nil, backupInvalid("隧道 %q 的类型必须是 frp 或 cf_tunnel", row.Name)
		}
		key := row.Name + "|" + row.TunnelType
		if _, exists := tunnelKeys[key]; exists {
			return nil, backupInvalid("隧道 %q（%s）重复", row.Name, row.TunnelType)
		}
		tunnelKeys[key] = struct{}{}
		if err := validateBackupTunnel(row, providerIDs); err != nil {
			return nil, err
		}
		// Runtime status is derived from the manager after import.
		row.Status = "stopped"
	}

	return &doc, nil
}

func validateBackupTunnel(row *model.Tunnel, providers map[uint]backupProvider) error {
	if strings.TrimSpace(row.ServerCfg) == "" {
		return backupInvalid("隧道 %q 缺少 server_cfg", row.Name)
	}
	if !json.Valid([]byte(row.ServerCfg)) {
		return backupInvalid("隧道 %q 的 server_cfg 必须是合法 JSON", row.Name)
	}
	if strings.TrimSpace(row.ProxiesCfg) == "" {
		row.ProxiesCfg = "[]"
	}
	if !json.Valid([]byte(row.ProxiesCfg)) {
		return backupInvalid("隧道 %q 的 proxies_cfg 必须是合法 JSON", row.Name)
	}

	switch row.TunnelType {
	case "frp":
		var server frpTunnelServer
		if err := json.Unmarshal([]byte(row.ServerCfg), &server); err != nil || server.ServerAddr == "" {
			return backupInvalid("FRP 隧道 %q 需要 server_addr", row.Name)
		}
		if server.ServerPort < 1 || server.ServerPort > 65535 {
			return backupInvalid("FRP 隧道 %q 的服务端端口必须在 1 到 65535 之间", row.Name)
		}
		var proxies []map[string]any
		if err := json.Unmarshal([]byte(row.ProxiesCfg), &proxies); err != nil {
			return backupInvalid("FRP 隧道 %q 的代理配置必须是 JSON 数组", row.Name)
		}
		allowed := map[string]bool{"tcp": true, "udp": true, "http": true, "https": true, "stcp": true}
		for _, proxy := range proxies {
			name, _ := proxy["name"].(string)
			proxyType, _ := proxy["type"].(string)
			if strings.TrimSpace(name) == "" || !allowed[proxyType] {
				return backupInvalid("FRP 隧道 %q 的每个代理都需要名称和有效类型", row.Name)
			}
			localPort, _ := proxy["localPort"].(float64)
			if localPort < 1 || localPort > 65535 {
				return backupInvalid("FRP 隧道 %q 的代理本地端口必须在 1 到 65535 之间", row.Name)
			}
			if proxyType == "tcp" || proxyType == "udp" {
				remotePort, _ := proxy["remotePort"].(float64)
				if remotePort < 1 || remotePort > 65535 {
					return backupInvalid("FRP 隧道 %q 的代理远程端口必须在 1 到 65535 之间", row.Name)
				}
			}
		}
	case "cf_tunnel":
		var server cfTunnelServer
		if err := json.Unmarshal([]byte(row.ServerCfg), &server); err != nil || server.AccountID == "" || server.TunnelID == "" {
			return backupInvalid("Cloudflare 隧道 %q 需要 account_id 与 tunnel_id", row.Name)
		}
		if server.ProviderID == 0 {
			return backupInvalid("Cloudflare 隧道 %q 需要 provider_id", row.Name)
		}
		provider, exists := providers[server.ProviderID]
		if !exists {
			return backupInvalid("Cloudflare 隧道 %q 引用了不存在的服务商", row.Name)
		}
		if dnsprovider.Normalize(provider.Vendor) != "cloudflare" {
			return backupInvalid("Cloudflare 隧道 %q 需要使用 Cloudflare 服务商", row.Name)
		}
		var ingress []map[string]any
		if err := json.Unmarshal([]byte(row.ProxiesCfg), &ingress); err != nil {
			return backupInvalid("Cloudflare 隧道 %q 的入口配置必须是 JSON 数组", row.Name)
		}
		for _, rule := range ingress {
			hostname, _ := rule["hostname"].(string)
			service, _ := rule["service"].(string)
			if strings.TrimSpace(hostname) == "" || strings.TrimSpace(service) == "" {
				return backupInvalid("Cloudflare 隧道 %q 的每条入口都需要主机名和服务地址", row.Name)
			}
		}
	}
	return nil
}

func (s *Server) applyBackup(ctx context.Context, mode string, doc *backupDocument) (backupImportResult, error) {
	result := backupImportResult{
		Mode: mode,
		Imported: backupCounts{
			Providers:    len(doc.Providers),
			Hosts:        len(doc.Hosts),
			Streams:      len(doc.Streams),
			Certificates: len(doc.Certificates),
			Ddns:         len(doc.Ddns),
			Tunnels:      len(doc.Tunnels),
		},
	}
	for _, cert := range doc.Certificates {
		if cert.SourceType == "acme" && cert.CertPEM == "" {
			result.Warnings = append(result.Warnings, fmt.Sprintf("证书 %s 没有证书文件，导入后需要手动续期", cert.Domains))
		}
	}
	var err error
	if mode == "replace" {
		err = s.replaceBackup(ctx, doc)
	} else {
		err = s.mergeBackup(ctx, doc)
	}
	return result, err
}

func (s *Server) replaceBackup(ctx context.Context, doc *backupDocument) error {
	materials := make(map[uint]certmanager.Material, len(doc.Certificates))
	for _, cert := range doc.Certificates {
		if cert.CertPEM != "" && cert.KeyPEM != "" {
			materials[cert.ID] = certmanager.Material{
				CertPEM: []byte(cert.CertPEM),
				KeyPEM:  []byte(cert.KeyPEM),
			}
		}
	}

	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := clearBusinessData(tx); err != nil {
			return err
		}
		for _, provider := range doc.Providers {
			sealed, err := s.cipher.Encrypt(provider.Credentials)
			if err != nil {
				return err
			}
			row := model.Provider{
				ID:          provider.ID,
				Name:        provider.Name,
				Vendor:      provider.Vendor,
				Credentials: sealed,
				CreatedAt:   provider.CreatedAt,
				UpdatedAt:   provider.UpdatedAt,
			}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
		}
		for _, cert := range doc.Certificates {
			row := model.Certificate{
				ID:         cert.ID,
				Domains:    cert.Domains,
				SourceType: cert.SourceType,
				ProviderID: cert.ProviderID,
				AcmeEmail:  cert.AcmeEmail,
				ExpiresAt:  cert.ExpiresAt,
				LastStatus: cert.LastStatus,
				CreatedAt:  cert.CreatedAt,
				UpdatedAt:  cert.UpdatedAt,
			}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
		}
		for _, host := range doc.Hosts {
			row := host
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
		}
		for _, stream := range doc.Streams {
			row := stream
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
		}
		for _, task := range doc.Ddns {
			row := task
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
		}
		for _, tunnel := range doc.Tunnels {
			row := tunnel
			row.Status = "stopped"
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := s.certs.Store().ReplaceAll(materials); err != nil {
		return fmt.Errorf("replace certificate files: %w", err)
	}
	return nil
}

func (s *Server) mergeBackup(ctx context.Context, doc *backupDocument) error {
	materials := make(map[uint]certmanager.Material, len(doc.Certificates))

	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		providerMap := make(map[uint]uint, len(doc.Providers))
		for _, provider := range doc.Providers {
			sealed, err := s.cipher.Encrypt(provider.Credentials)
			if err != nil {
				return err
			}
			var existing model.Provider
			err = tx.Where("name = ?", provider.Name).Order("id asc").First(&existing).Error
			switch {
			case errors.Is(err, gorm.ErrRecordNotFound):
				row := model.Provider{
					Name:        provider.Name,
					Vendor:      provider.Vendor,
					Credentials: sealed,
					CreatedAt:   provider.CreatedAt,
					UpdatedAt:   provider.UpdatedAt,
				}
				if err := tx.Create(&row).Error; err != nil {
					return err
				}
				providerMap[provider.ID] = row.ID
			case err != nil:
				return err
			default:
				existing.Vendor = provider.Vendor
				existing.Credentials = sealed
				existing.UpdatedAt = time.Now()
				if err := tx.Save(&existing).Error; err != nil {
					return err
				}
				providerMap[provider.ID] = existing.ID
			}
		}

		var currentCerts []model.Certificate
		if err := tx.Order("id asc").Find(&currentCerts).Error; err != nil {
			return err
		}
		certByDomains := make(map[string]*model.Certificate, len(currentCerts))
		for i := range currentCerts {
			key := canonicalCertDomains(currentCerts[i].Domains)
			if _, exists := certByDomains[key]; !exists {
				certByDomains[key] = &currentCerts[i]
			}
		}

		certMap := make(map[uint]uint, len(doc.Certificates))
		for _, cert := range doc.Certificates {
			var providerID *uint
			if cert.ProviderID != nil {
				mapped, exists := providerMap[*cert.ProviderID]
				if !exists {
					return fmt.Errorf("certificate %q references missing provider %d", cert.Domains, *cert.ProviderID)
				}
				providerID = &mapped
			}
			existing, found := certByDomains[canonicalCertDomains(cert.Domains)]
			if !found {
				row := model.Certificate{
					Domains:    cert.Domains,
					SourceType: cert.SourceType,
					ProviderID: providerID,
					AcmeEmail:  cert.AcmeEmail,
					ExpiresAt:  cert.ExpiresAt,
					LastStatus: cert.LastStatus,
					CreatedAt:  cert.CreatedAt,
					UpdatedAt:  cert.UpdatedAt,
				}
				if err := tx.Create(&row).Error; err != nil {
					return err
				}
				certMap[cert.ID] = row.ID
				if cert.CertPEM != "" {
					materials[row.ID] = certmanager.Material{CertPEM: []byte(cert.CertPEM), KeyPEM: []byte(cert.KeyPEM)}
				}
				continue
			}
			existing.SourceType = cert.SourceType
			existing.ProviderID = providerID
			existing.AcmeEmail = cert.AcmeEmail
			if !cert.ExpiresAt.IsZero() {
				existing.ExpiresAt = cert.ExpiresAt
			}
			if cert.LastStatus != "" {
				existing.LastStatus = cert.LastStatus
			}
			existing.UpdatedAt = time.Now()
			if err := tx.Save(existing).Error; err != nil {
				return err
			}
			certMap[cert.ID] = existing.ID
			if cert.CertPEM != "" {
				materials[existing.ID] = certmanager.Material{CertPEM: []byte(cert.CertPEM), KeyPEM: []byte(cert.KeyPEM)}
			}
		}

		for _, host := range doc.Hosts {
			var certID *uint
			if host.CertID != nil {
				mapped, exists := certMap[*host.CertID]
				if !exists {
					return fmt.Errorf("host %q references missing certificate %d", host.Domain, *host.CertID)
				}
				certID = &mapped
			}
			var existing model.GatewayHost
			err := tx.Where("domain = ?", host.Domain).First(&existing).Error
			switch {
			case errors.Is(err, gorm.ErrRecordNotFound):
				row := model.GatewayHost{
					Enabled:       host.Enabled,
					Domain:        host.Domain,
					RouteType:     host.RouteType,
					Target:        host.Target,
					StaticSPA:     host.StaticSPA,
					CompressGzip:  host.CompressGzip,
					EnableTLS:     host.EnableTLS,
					ForceHTTPS:    host.ForceHTTPS,
					CertID:        certID,
					SkipTLSVerify: host.SkipTLSVerify,
					CustomHeaders: host.CustomHeaders,
					CreatedAt:     host.CreatedAt,
					UpdatedAt:     host.UpdatedAt,
				}
				if err := tx.Create(&row).Error; err != nil {
					return err
				}
			case err != nil:
				return err
			default:
				existing.Enabled = host.Enabled
				existing.RouteType = host.RouteType
				existing.Target = host.Target
				existing.StaticSPA = host.StaticSPA
				existing.CompressGzip = host.CompressGzip
				existing.EnableTLS = host.EnableTLS
				existing.ForceHTTPS = host.ForceHTTPS
				existing.CertID = certID
				existing.SkipTLSVerify = host.SkipTLSVerify
				existing.CustomHeaders = host.CustomHeaders
				existing.UpdatedAt = time.Now()
				if err := tx.Save(&existing).Error; err != nil {
					return err
				}
			}
		}

		for _, stream := range doc.Streams {
			var existing model.StreamForward
			err := tx.Where("listen_port = ?", stream.ListenPort).First(&existing).Error
			switch {
			case errors.Is(err, gorm.ErrRecordNotFound):
				row := model.StreamForward{
					Name:       stream.Name,
					Enabled:    stream.Enabled,
					Protocol:   stream.Protocol,
					ListenPort: stream.ListenPort,
					TargetAddr: stream.TargetAddr,
					CreatedAt:  stream.CreatedAt,
					UpdatedAt:  stream.UpdatedAt,
				}
				if err := tx.Create(&row).Error; err != nil {
					return err
				}
			case err != nil:
				return err
			default:
				existing.Name = stream.Name
				existing.Enabled = stream.Enabled
				existing.Protocol = stream.Protocol
				existing.TargetAddr = stream.TargetAddr
				existing.UpdatedAt = time.Now()
				if err := tx.Save(&existing).Error; err != nil {
					return err
				}
			}
		}

		for _, task := range doc.Ddns {
			providerID, exists := providerMap[task.ProviderID]
			if !exists {
				return fmt.Errorf("DDNS task %q references missing provider %d", task.Name, task.ProviderID)
			}
			var existing model.DdnsTask
			err := tx.Where("domain = ? AND ip_version = ?", task.Domain, task.IPVersion).First(&existing).Error
			switch {
			case errors.Is(err, gorm.ErrRecordNotFound):
				row := model.DdnsTask{
					Name:       task.Name,
					Enabled:    task.Enabled,
					ProviderID: providerID,
					Domain:     task.Domain,
					IPVersion:  task.IPVersion,
					IPSource:   task.IPSource,
					SourceVal:  task.SourceVal,
					LastIP:     task.LastIP,
					LastSyncAt: task.LastSyncAt,
					LastStatus: task.LastStatus,
					CreatedAt:  task.CreatedAt,
					UpdatedAt:  task.UpdatedAt,
				}
				if err := tx.Create(&row).Error; err != nil {
					return err
				}
			case err != nil:
				return err
			default:
				existing.Name = task.Name
				existing.Enabled = task.Enabled
				existing.ProviderID = providerID
				existing.IPSource = task.IPSource
				existing.SourceVal = task.SourceVal
				existing.UpdatedAt = time.Now()
				if err := tx.Save(&existing).Error; err != nil {
					return err
				}
			}
		}

		for _, tunnel := range doc.Tunnels {
			serverCfg, err := remapTunnelServerCfg(tunnel.ServerCfg, tunnel.TunnelType, providerMap)
			if err != nil {
				return fmt.Errorf("tunnel %q: %w", tunnel.Name, err)
			}
			var existing model.Tunnel
			err = tx.Where("name = ? AND tunnel_type = ?", tunnel.Name, tunnel.TunnelType).First(&existing).Error
			switch {
			case errors.Is(err, gorm.ErrRecordNotFound):
				row := model.Tunnel{
					Name:       tunnel.Name,
					Enabled:    tunnel.Enabled,
					TunnelType: tunnel.TunnelType,
					ServerCfg:  serverCfg,
					ProxiesCfg: tunnel.ProxiesCfg,
					Status:     "stopped",
					CreatedAt:  tunnel.CreatedAt,
					UpdatedAt:  tunnel.UpdatedAt,
				}
				if err := tx.Create(&row).Error; err != nil {
					return err
				}
			case err != nil:
				return err
			default:
				existing.Enabled = tunnel.Enabled
				existing.ServerCfg = serverCfg
				existing.ProxiesCfg = tunnel.ProxiesCfg
				existing.Status = "stopped"
				existing.UpdatedAt = time.Now()
				if err := tx.Save(&existing).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for id, material := range materials {
		if err := s.certs.Store().Save(id, material.CertPEM, material.KeyPEM); err != nil {
			return fmt.Errorf("save certificate %d files: %w", id, err)
		}
	}
	return nil
}

func clearBusinessData(tx *gorm.DB) error {
	for _, row := range []any{
		&model.GatewayHost{},
		&model.StreamForward{},
		&model.DdnsTask{},
		&model.Tunnel{},
		&model.Certificate{},
		&model.Provider{},
	} {
		if err := tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(row).Error; err != nil {
			return err
		}
	}
	return nil
}

func canonicalCertDomains(raw string) string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r' || r == ' ' || r == '\t'
	})
	for i, part := range parts {
		parts[i] = strings.ToLower(strings.TrimSpace(part))
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

func remapTunnelServerCfg(raw, tunnelType string, providerMap map[uint]uint) (string, error) {
	if tunnelType != "cf_tunnel" {
		return raw, nil
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return "", fmt.Errorf("解析 server_cfg 失败：%w", err)
	}
	value, ok := cfg["provider_id"].(float64)
	if !ok {
		return "", fmt.Errorf("server_cfg 缺少 provider_id")
	}
	oldID := uint(value)
	mapped, exists := providerMap[oldID]
	if !exists {
		return "", fmt.Errorf("引用了未导入的服务商 %d", oldID)
	}
	cfg["provider_id"] = mapped
	out, err := json.Marshal(cfg)
	if err != nil {
		return "", fmt.Errorf("序列化 server_cfg 失败：%w", err)
	}
	return string(out), nil
}
