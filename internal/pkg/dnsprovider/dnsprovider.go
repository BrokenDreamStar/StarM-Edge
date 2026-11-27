package dnsprovider

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/go-acme/lego/v5/challenge"
	"github.com/go-acme/lego/v5/providers/dns/alidns"
	"github.com/go-acme/lego/v5/providers/dns/cloudflare"
	"github.com/go-acme/lego/v5/providers/dns/godaddy"
	"github.com/go-acme/lego/v5/providers/dns/huaweicloud"
	"github.com/go-acme/lego/v5/providers/dns/namecheap"
	"github.com/go-acme/lego/v5/providers/dns/route53"
	"github.com/go-acme/lego/v5/providers/dns/tencentcloud"
	libdnsalidns "github.com/libdns/alidns"
	libdnscloudflare "github.com/libdns/cloudflare"
	libdnsgodaddy "github.com/libdns/godaddy"
	libdnshuaweicloud "github.com/libdns/huaweicloud"
	"github.com/libdns/libdns"
	libdnsnamecheap "github.com/libdns/namecheap"
	libdnsroute53 "github.com/libdns/route53"
	libdnstencent "github.com/libdns/tencentcloud"
)

const (
	defaultHuaweiRegion  = "cn-south-1"
	defaultRoute53Region = "us-east-1"
)

// Credentials is the union of the supported provider credential shapes.
type Credentials struct {
	APIToken        string `json:"api_token"`
	ZoneToken       string `json:"zone_token"`
	APIKey          string `json:"api_key"`
	APISecret       string `json:"api_secret"`
	APIUser         string `json:"api_user"`
	ClientIP        string `json:"client_ip"`
	AccessKeyID     string `json:"access_key_id"`
	AccessKeySecret string `json:"access_key_secret"`
	SecretID        string `json:"secret_id"`
	SecretKey       string `json:"secret_key"`
	Region          string `json:"region"`
	SecurityToken   string `json:"security_token"`
	HostedZoneID    string `json:"hosted_zone_id"`
}

func Parse(vendor string, raw []byte) (Credentials, error) {
	var creds Credentials
	if err := json.Unmarshal(raw, &creds); err != nil {
		return creds, fmt.Errorf("解析 %s 凭据失败：%w", vendor, err)
	}
	switch Normalize(vendor) {
	case "cloudflare":
		if creds.APIToken == "" {
			return creds, errors.New("Cloudflare 需要 api_token")
		}
	case "alidns":
		if creds.AccessKeyID == "" || creds.AccessKeySecret == "" {
			return creds, errors.New("阿里云 DNS 需要 access_key_id 与 access_key_secret")
		}
	case "dnspod":
		if creds.SecretID == "" || creds.SecretKey == "" {
			return creds, errors.New("DNSPod 需要 secret_id 与 secret_key")
		}
	case "huaweicloud":
		if creds.AccessKeyID == "" || creds.AccessKeySecret == "" {
			return creds, errors.New("华为云 DNS 需要 access_key_id 与 access_key_secret")
		}
	case "route53":
		if creds.AccessKeyID == "" || creds.AccessKeySecret == "" {
			return creds, errors.New("AWS Route 53 需要 access_key_id 与 access_key_secret")
		}
	case "godaddy":
		if creds.APIKey == "" || creds.APISecret == "" {
			return creds, errors.New("GoDaddy 需要 api_key 与 api_secret")
		}
	case "namecheap":
		if creds.APIUser == "" || creds.APIKey == "" {
			return creds, errors.New("Namecheap 需要 api_user 与 api_key")
		}
	default:
		return creds, fmt.Errorf("不支持的 DNS 服务商 %q", vendor)
	}
	return creds, nil
}

// Provider is the subset of libdns capabilities used by the DDNS engine.
type Provider interface {
	libdns.RecordGetter
	libdns.RecordAppender
	libdns.RecordSetter
	libdns.RecordDeleter
}

// LibDNS builds the provider used by the DDNS engine.
func LibDNS(vendor string, creds Credentials) (Provider, error) {
	switch Normalize(vendor) {
	case "cloudflare":
		return &libdnscloudflare.Provider{APIToken: creds.APIToken, ZoneToken: creds.ZoneToken}, nil
	case "alidns":
		return &libdnsalidns.Provider{CredentialInfo: libdnsalidns.CredentialInfo{
			AccessKeyID:     creds.AccessKeyID,
			AccessKeySecret: creds.AccessKeySecret,
			RegionID:        creds.Region,
			SecurityToken:   creds.SecurityToken,
		}}, nil
	case "dnspod":
		region := creds.Region
		if region == "" {
			region = "ap-guangzhou"
		}
		return &libdnstencent.Provider{
			SecretId:     creds.SecretID,
			SecretKey:    creds.SecretKey,
			SessionToken: creds.SecurityToken,
			Region:       region,
		}, nil
	case "huaweicloud":
		return &libdnshuaweicloud.Provider{
			AccessKeyId:     creds.AccessKeyID,
			SecretAccessKey: creds.AccessKeySecret,
			RegionId:        regionOr(creds.Region, defaultHuaweiRegion),
		}, nil
	case "route53":
		return &libdnsroute53.Provider{
			AccessKeyId:     creds.AccessKeyID,
			SecretAccessKey: creds.AccessKeySecret,
			SessionToken:    creds.SecurityToken,
			Region:          regionOr(creds.Region, defaultRoute53Region),
			HostedZoneID:    creds.HostedZoneID,
		}, nil
	case "godaddy":
		return &libdnsgodaddy.Provider{APIToken: creds.APIKey + ":" + creds.APISecret}, nil
	case "namecheap":
		return &libdnsnamecheap.Provider{
			APIKey:   creds.APIKey,
			User:     creds.APIUser,
			ClientIP: creds.ClientIP,
		}, nil
	default:
		return nil, fmt.Errorf("不支持的 DNS 服务商 %q", vendor)
	}
}

// Lego builds the DNS-01 challenge provider used by ACME.
func Lego(vendor string, creds Credentials) (challenge.Provider, error) {
	switch Normalize(vendor) {
	case "cloudflare":
		cfg := cloudflare.NewDefaultConfig()
		cfg.AuthToken = creds.APIToken
		cfg.ZoneToken = creds.ZoneToken
		return cloudflare.NewDNSProviderConfig(cfg)
	case "alidns":
		cfg := alidns.NewDefaultConfig()
		cfg.APIKey = creds.AccessKeyID
		cfg.SecretKey = creds.AccessKeySecret
		cfg.RegionID = creds.Region
		cfg.SecurityToken = creds.SecurityToken
		return alidns.NewDNSProviderConfig(cfg)
	case "dnspod":
		cfg := tencentcloud.NewDefaultConfig()
		cfg.SecretID = creds.SecretID
		cfg.SecretKey = creds.SecretKey
		cfg.Region = regionOr(creds.Region, "ap-guangzhou")
		cfg.SessionToken = creds.SecurityToken
		return tencentcloud.NewDNSProviderConfig(cfg)
	case "huaweicloud":
		cfg := huaweicloud.NewDefaultConfig()
		cfg.AccessKeyID = creds.AccessKeyID
		cfg.SecretAccessKey = creds.AccessKeySecret
		cfg.Region = regionOr(creds.Region, defaultHuaweiRegion)
		return huaweicloud.NewDNSProviderConfig(cfg)
	case "route53":
		cfg := route53.NewDefaultConfig()
		cfg.AccessKeyID = creds.AccessKeyID
		cfg.SecretAccessKey = creds.AccessKeySecret
		cfg.SessionToken = creds.SecurityToken
		cfg.Region = regionOr(creds.Region, defaultRoute53Region)
		cfg.HostedZoneID = creds.HostedZoneID
		return route53.NewDNSProviderConfig(cfg)
	case "godaddy":
		cfg := godaddy.NewDefaultConfig()
		cfg.APIKey = creds.APIKey
		cfg.APISecret = creds.APISecret
		return godaddy.NewDNSProviderConfig(cfg)
	case "namecheap":
		cfg := namecheap.NewDefaultConfig()
		cfg.APIUser = creds.APIUser
		cfg.APIKey = creds.APIKey
		cfg.ClientIP = creds.ClientIP
		return namecheap.NewDNSProviderConfig(cfg)
	default:
		return nil, fmt.Errorf("不支持的 DNS 服务商 %q", vendor)
	}
}

// Normalize maps vendor aliases to the canonical identifier stored in the database.
func Normalize(vendor string) string {
	switch strings.ToLower(strings.TrimSpace(vendor)) {
	case "huawei", "huaweicloud":
		return "huaweicloud"
	case "aws", "awsroute53", "route-53", "route53":
		return "route53"
	case "godaddy":
		return "godaddy"
	case "namecheap":
		return "namecheap"
	default:
		return strings.ToLower(strings.TrimSpace(vendor))
	}
}

func regionOr(value, fallback string) string {
	if region := strings.TrimSpace(value); region != "" {
		return region
	}
	return fallback
}
