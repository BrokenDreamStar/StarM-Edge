package dnsprovider

import (
	"encoding/json"
	"testing"
)

func rawCredentials(t *testing.T, values map[string]string) []byte {
	t.Helper()
	raw, err := json.Marshal(values)
	if err != nil {
		t.Fatalf("marshal credentials: %v", err)
	}
	return raw
}

func TestNormalizeVendor(t *testing.T) {
	cases := map[string]string{
		"Cloudflare":  "cloudflare",
		" alidns ":    "alidns",
		"dnspod":      "dnspod",
		"huawei":      "huaweicloud",
		"HuaweiCloud": "huaweicloud",
		"aws":         "route53",
		"route-53":    "route53",
		"AWSRoute53":  "route53",
		"GoDaddy":     "godaddy",
		"Namecheap":   "namecheap",
	}
	for input, want := range cases {
		if got := Normalize(input); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestParseVendors(t *testing.T) {
	cases := []struct {
		vendor string
		values map[string]string
	}{
		{"cloudflare", map[string]string{"api_token": "token"}},
		{"alidns", map[string]string{"access_key_id": "ak", "access_key_secret": "sk"}},
		{"dnspod", map[string]string{"secret_id": "id", "secret_key": "key"}},
		{"huaweicloud", map[string]string{"access_key_id": "ak", "access_key_secret": "sk"}},
		{"route53", map[string]string{"access_key_id": "ak", "access_key_secret": "sk"}},
		{"godaddy", map[string]string{"api_key": "key", "api_secret": "secret"}},
		{"namecheap", map[string]string{"api_user": "user", "api_key": "key", "client_ip": "203.0.113.10"}},
	}
	for _, tc := range cases {
		t.Run(tc.vendor, func(t *testing.T) {
			creds, err := Parse(tc.vendor, rawCredentials(t, tc.values))
			if err != nil {
				t.Fatalf("Parse(%s): %v", tc.vendor, err)
			}
			if _, err := LibDNS(tc.vendor, creds); err != nil {
				t.Fatalf("LibDNS(%s): %v", tc.vendor, err)
			}
			// 华为云的 lego provider 在构造时会用凭据请求 IAM 以解析 project id，
			// 单元测试使用假凭据会触发 401，因此只验证 libdns 一侧。
			if tc.vendor != "huaweicloud" {
				if _, err := Lego(tc.vendor, creds); err != nil {
					t.Fatalf("Lego(%s): %v", tc.vendor, err)
				}
			}
		})
	}
}

func TestParseRejectsMissingCredentials(t *testing.T) {
	cases := []struct {
		vendor string
		values map[string]string
	}{
		{"cloudflare", map[string]string{}},
		{"alidns", map[string]string{"access_key_id": "ak"}},
		{"dnspod", map[string]string{"secret_id": "id"}},
		{"huaweicloud", map[string]string{"access_key_id": "ak"}},
		{"route53", map[string]string{"access_key_secret": "sk"}},
		{"godaddy", map[string]string{"api_key": "key"}},
		{"namecheap", map[string]string{"api_key": "key"}},
	}
	for _, tc := range cases {
		t.Run(tc.vendor, func(t *testing.T) {
			if _, err := Parse(tc.vendor, rawCredentials(t, tc.values)); err == nil {
				t.Fatalf("Parse(%s) accepted incomplete credentials", tc.vendor)
			}
		})
	}
}

func TestParseRejectsUnknownVendor(t *testing.T) {
	if _, err := Parse("unknown", rawCredentials(t, map[string]string{"api_token": "token"})); err == nil {
		t.Fatal("Parse accepted unknown vendor")
	}
}

func TestParseRejectsInvalidJSON(t *testing.T) {
	if _, err := Parse("cloudflare", []byte("not-json")); err == nil {
		t.Fatal("Parse accepted invalid JSON")
	}
}

func TestLibDNSRejectsUnknownVendor(t *testing.T) {
	if _, err := LibDNS("unknown", Credentials{}); err == nil {
		t.Fatal("LibDNS accepted unknown vendor")
	}
}

func TestLegoRejectsUnknownVendor(t *testing.T) {
	if _, err := Lego("unknown", Credentials{}); err == nil {
		t.Fatal("Lego accepted unknown vendor")
	}
}
