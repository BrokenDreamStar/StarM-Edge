package api

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/labstack/echo/v5"
)

func parseID(c *echo.Context) (uint, error) {
	raw := c.Param("id")
	value, err := strconv.ParseUint(raw, 10, 32)
	if err != nil || value == 0 {
		return 0, fmt.Errorf("无效的 ID：%q", raw)
	}
	return uint(value), nil
}

func normalizeDomain(raw string, allowWildcard bool) (string, error) {
	domain := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
	if domain == "" {
		return "", fmt.Errorf("域名不能为空")
	}
	if allowWildcard && strings.HasPrefix(domain, "*.") {
		base, err := normalizeDomain(strings.TrimPrefix(domain, "*."), false)
		if err != nil {
			return "", err
		}
		return "*." + base, nil
	}
	if strings.ContainsAny(domain, "/*:@ \t\r\n") {
		return "", fmt.Errorf("域名格式无效：%q", raw)
	}
	labels := strings.Split(domain, ".")
	if len(labels) < 2 {
		return "", fmt.Errorf("域名 %q 必须包含点号", raw)
	}
	for _, label := range labels {
		if label == "" || len(label) > 63 {
			return "", fmt.Errorf("域名 %q 包含无效的标签", raw)
		}
		if strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return "", fmt.Errorf("域名 %q 包含无效的标签", raw)
		}
		for _, char := range label {
			if (char < 'a' || char > 'z') && (char < '0' || char > '9') && char != '-' {
				return "", fmt.Errorf("域名 %q 包含无效字符", raw)
			}
		}
	}
	return domain, nil
}

func normalizeTarget(raw string) (string, error) {
	target := strings.TrimSpace(raw)
	if target == "" {
		return "", fmt.Errorf("目标不能为空")
	}
	parsed, err := url.Parse(target)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("目标必须是完整的 http(s) URL")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("目标协议必须是 http 或 https")
	}
	return target, nil
}

func normalizeTargetAddr(raw string) (string, error) {
	target := strings.TrimSpace(raw)
	host, port, err := net.SplitHostPort(target)
	if err != nil || host == "" || port == "" {
		return "", fmt.Errorf("目标必须是 host:port 格式")
	}
	if _, err := strconv.Atoi(port); err != nil {
		return "", fmt.Errorf("目标端口必须是数字")
	}
	return target, nil
}

func decodeJSONObject(raw json.RawMessage) ([]byte, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		raw = []byte(text)
	}
	var object map[string]any
	if err := json.Unmarshal(raw, &object); err != nil {
		return nil, fmt.Errorf("凭据必须是 JSON 对象")
	}
	return json.Marshal(object)
}

// plainCredentialKeys 列出非敏感配置项，列表接口原样返回，便于用户确认区域与托管区。
var plainCredentialKeys = map[string]bool{
	"region":         true,
	"client_ip":      true,
	"hosted_zone_id": true,
}

func maskCredentials(plain []byte) map[string]any {
	out := map[string]any{}
	if len(plain) == 0 {
		return out
	}
	if err := json.Unmarshal(plain, &out); err != nil {
		return map[string]any{}
	}
	for key, value := range out {
		if text, ok := value.(string); ok && text != "" && !plainCredentialKeys[key] {
			out[key] = "********"
		}
	}
	return out
}
