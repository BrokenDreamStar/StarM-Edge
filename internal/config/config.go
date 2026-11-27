package config

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

const (
	defaultAdminAddr   = ":28080"
	defaultHTTPAddr    = ":80"
	defaultHTTPSAddr   = ":443"
	defaultDataDirName = ".starm-edge"
	defaultACMEDir     = "https://acme-v02.api.letsencrypt.org/directory"
	defaultRingSize    = 500
)

// Config contains all runtime configuration for StarM-Edge.
type Config struct {
	AdminAddr        string
	AdminAllowPublic bool
	ResetAdmin       bool
	AdminTLSCert     string
	AdminTLSKey      string
	HTTPAddr         string
	HTTPSAddr        string
	DataDir          string
	DBPath           string
	ACMEDirectory    string
	ACMEEmail        string
	CloudflaredBin   string
	RingSize         int
}

// Load parses flags and environment variables. Environment values provide
// defaults and explicit flags take precedence.
func Load(args []string) (*Config, error) {
	cfg := &Config{
		AdminAddr:        envOr("STARM_EDGE_ADMIN_ADDR", defaultAdminAddr),
		AdminAllowPublic: envBoolOr("STARM_EDGE_ADMIN_ALLOW_PUBLIC", false),
		ResetAdmin:       envBoolOr("STARM_EDGE_RESET_ADMIN", false),
		AdminTLSCert:     os.Getenv("STARM_EDGE_ADMIN_TLS_CERT"),
		AdminTLSKey:      os.Getenv("STARM_EDGE_ADMIN_TLS_KEY"),
		HTTPAddr:         envOr("STARM_EDGE_HTTP_ADDR", defaultHTTPAddr),
		HTTPSAddr:        envOr("STARM_EDGE_HTTPS_ADDR", defaultHTTPSAddr),
		DataDir:          envDataDir(),
		DBPath:           os.Getenv("STARM_EDGE_DB_PATH"),
		ACMEDirectory:    envOr("STARM_EDGE_ACME_DIRECTORY", defaultACMEDir),
		ACMEEmail:        os.Getenv("STARM_EDGE_ACME_EMAIL"),
		CloudflaredBin:   envOr("STARM_EDGE_CLOUDFLARED_BIN", "cloudflared"),
		RingSize:         envIntOr("STARM_EDGE_RING_SIZE", defaultRingSize),
	}

	fs := flag.NewFlagSet("starm-edge", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.StringVar(&cfg.AdminAddr, "admin-addr", cfg.AdminAddr, "管理控制台监听地址")
	fs.BoolVar(&cfg.AdminAllowPublic, "admin-allow-public", cfg.AdminAllowPublic, "临时允许公网访问管理控制台（运行时覆盖，不写入设置）")
	fs.BoolVar(&cfg.ResetAdmin, "reset-admin", cfg.ResetAdmin, "清空管理员凭据并重新进入首次初始化流程")
	fs.StringVar(&cfg.AdminTLSCert, "admin-tls-cert", cfg.AdminTLSCert, "管理控制台 TLS 证书路径")
	fs.StringVar(&cfg.AdminTLSKey, "admin-tls-key", cfg.AdminTLSKey, "管理控制台 TLS 私钥路径")
	fs.StringVar(&cfg.HTTPAddr, "http-addr", cfg.HTTPAddr, "网关 HTTP 监听地址")
	fs.StringVar(&cfg.HTTPSAddr, "https-addr", cfg.HTTPSAddr, "网关 HTTPS 监听地址")
	fs.StringVar(&cfg.DataDir, "data-dir", cfg.DataDir, "数据目录")
	fs.StringVar(&cfg.DBPath, "db", cfg.DBPath, "SQLite 数据库路径（默认 <data-dir>/starm-edge.db）")
	fs.StringVar(&cfg.ACMEDirectory, "acme-directory", cfg.ACMEDirectory, "ACME 目录 URL")
	fs.StringVar(&cfg.ACMEEmail, "acme-email", cfg.ACMEEmail, "默认 ACME 账户邮箱")
	fs.StringVar(&cfg.CloudflaredBin, "cloudflared", cfg.CloudflaredBin, "cloudflared 可执行文件路径")
	fs.IntVar(&cfg.RingSize, "ring-size", cfg.RingSize, "内存日志环大小")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}

	if cfg.DataDir == "" {
		return nil, errors.New("无法确定数据目录：请使用 --data-dir 或 STARM_EDGE_DATA_DIR 指定")
	}
	if cfg.DBPath == "" {
		cfg.DBPath = filepath.Join(cfg.DataDir, "starm-edge.db")
	}
	if cfg.RingSize < 1 {
		return nil, errors.New("日志环大小必须为正数")
	}
	if (cfg.AdminTLSCert == "") != (cfg.AdminTLSKey == "") {
		return nil, errors.New("管理控制台 TLS 证书与私钥必须同时提供")
	}
	if cfg.AdminTLSCert != "" {
		if _, err := os.Stat(cfg.AdminTLSCert); err != nil {
			return nil, fmt.Errorf("读取管理控制台证书失败：%w", err)
		}
		if _, err := os.Stat(cfg.AdminTLSKey); err != nil {
			return nil, fmt.Errorf("读取管理控制台私钥失败：%w", err)
		}
	}
	return cfg, nil
}

// CertDir returns the directory that stores certificate files.
func (c *Config) CertDir() string {
	return filepath.Join(c.DataDir, "certs")
}

// EnsureDataDir creates the 数据目录 when it does not exist.
func (c *Config) EnsureDataDir() error {
	if err := os.MkdirAll(c.DataDir, 0o700); err != nil {
		return fmt.Errorf("创建数据目录失败：%w", err)
	}
	return nil
}

// MasterKey loads STARM_EDGE_MASTER_KEY when present, otherwise reads or
// creates <data-dir>/master.key with 0600 permissions.
func (c *Config) MasterKey() ([]byte, error) {
	if raw := os.Getenv("STARM_EDGE_MASTER_KEY"); raw != "" {
		key, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			return nil, fmt.Errorf("解析 STARM_EDGE_MASTER_KEY 失败：%w", err)
		}
		if len(key) != 32 {
			return nil, fmt.Errorf("STARM_EDGE_MASTER_KEY 必须解码为 32 字节，实际为 %d", len(key))
		}
		return key, nil
	}

	path := filepath.Join(c.DataDir, "master.key")
	data, err := os.ReadFile(path)
	if err == nil {
		if len(data) != 32 {
			return nil, fmt.Errorf("主密钥 %s 长度无效：%d", path, len(data))
		}
		return data, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("读取主密钥失败：%w", err)
	}

	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("生成主密钥失败：%w", err)
	}
	if err := os.WriteFile(path, key, 0o600); err != nil {
		return nil, fmt.Errorf("写入主密钥失败：%w", err)
	}
	return key, nil
}

// envDataDir resolves the data directory from STARM_EDGE_DATA_DIR or the
// default <home>/.starm-edge. It returns an empty string when neither is
// available, so Load can report a clear error unless a flag is provided.
func envDataDir() string {
	if dir := os.Getenv("STARM_EDGE_DATA_DIR"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, defaultDataDirName)
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envIntOr(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		return fallback
	}
	return n
}

func envBoolOr(key string, fallback bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return parsed
}
