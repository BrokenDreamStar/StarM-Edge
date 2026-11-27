package model

import "time"

// SystemConfig stores small runtime settings, including administrator credentials and the security policy.
type SystemConfig struct {
	Key       string    `gorm:"primaryKey;size:64" json:"key"`
	Value     string    `gorm:"type:text" json:"value"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Provider holds cloud DNS/API credentials shared by DDNS, ACME and CF Tunnel.
type Provider struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	Name        string    `gorm:"size:128;not null" json:"name"`
	Vendor      string    `gorm:"size:32;not null" json:"vendor"` // cloudflare | alidns | dnspod
	Credentials string    `gorm:"type:text;not null" json:"credentials"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// GatewayHost is an HTTP reverse proxy or static site rule.
type GatewayHost struct {
	ID            uint      `gorm:"primaryKey" json:"id"`
	Enabled       bool      `json:"enabled"`
	Domain        string    `gorm:"size:255;uniqueIndex;not null" json:"domain"`
	RouteType     string    `gorm:"size:32;not null" json:"route_type"` // reverse_proxy | static_site
	Target        string    `gorm:"size:512;not null" json:"target"`
	StaticSPA     bool      `gorm:"default:false" json:"static_spa"`
	CompressGzip  bool      `json:"compress_gzip"`
	EnableTLS     bool      `json:"enable_tls"`
	ForceHTTPS    bool      `json:"force_https"`
	CertID        *uint     `gorm:"index" json:"cert_id"`
	SkipTLSVerify bool      `json:"skip_tls_verify"`
	CustomHeaders string    `gorm:"type:text" json:"custom_headers"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// StreamForward is a TCP/UDP port forwarding rule.
type StreamForward struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	Name       string    `gorm:"size:128;not null" json:"name"`
	Enabled    bool      `json:"enabled"`
	Protocol   string    `gorm:"size:16;not null" json:"protocol"` // tcp | udp | both
	ListenPort int       `gorm:"not null;uniqueIndex:idx_proto_port" json:"listen_port"`
	TargetAddr string    `gorm:"size:255;not null" json:"target_addr"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// Certificate is an ACME-issued or manually uploaded TLS certificate.
// Only metadata lives here: the PEM chain and private key are stored as
// files under <data-dir>/certs/<id>/cert.pem and key.pem.
type Certificate struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	Domains    string    `gorm:"size:512;not null" json:"domains"`
	SourceType string    `gorm:"size:32;not null" json:"source_type"` // acme | manual
	ProviderID *uint     `json:"provider_id"`
	AcmeEmail  string    `gorm:"size:128" json:"acme_email"`
	ExpiresAt  time.Time `json:"expires_at"`
	LastStatus string    `gorm:"size:255" json:"last_status"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// DdnsTask updates one DNS record when the detected address changes.
type DdnsTask struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	Name       string    `gorm:"size:128;not null" json:"name"`
	Enabled    bool      `json:"enabled"`
	ProviderID uint      `gorm:"not null" json:"provider_id"`
	Domain     string    `gorm:"size:255;not null" json:"domain"`
	IPVersion  string    `gorm:"size:8;not null" json:"ip_version"` // ipv4 | ipv6
	IPSource   string    `gorm:"size:16;not null" json:"ip_source"` // api | interface
	SourceVal  string    `gorm:"size:255;not null" json:"source_val"`
	LastIP     string    `gorm:"size:64" json:"last_ip"`
	LastSyncAt time.Time `json:"last_sync_at"`
	LastStatus string    `gorm:"size:255" json:"last_status"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// Tunnel represents an in-process FRP client or a Cloudflare Zero Trust tunnel.
type Tunnel struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	Name       string    `gorm:"size:128;not null" json:"name"`
	Enabled    bool      `json:"enabled"`
	TunnelType string    `gorm:"size:32;not null" json:"tunnel_type"` // frp | cf_tunnel
	ServerCfg  string    `gorm:"type:text;not null" json:"server_cfg"`
	ProxiesCfg string    `gorm:"type:text;not null" json:"proxies_cfg"`
	Status     string    `gorm:"size:255" json:"status"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}
