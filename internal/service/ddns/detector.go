package ddns

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"
)

var ipToken = regexp.MustCompile(`[0-9a-fA-F:.]+`)

// Detector resolves the current public or interface address for a task.
type Detector struct {
	client *http.Client
}

func NewDetector() *Detector {
	return &Detector{client: &http.Client{
		Timeout: 15 * time.Second,
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          20,
			IdleConnTimeout:       60 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 10 * time.Second,
		},
	}}
}

// Detect returns an address from the configured source.
func (d *Detector) Detect(ctx context.Context, source, value, ipVersion string) (string, error) {
	switch source {
	case "interface":
		return detectInterface(value, ipVersion)
	case "api":
		return d.detectAPI(ctx, value, ipVersion)
	default:
		return "", fmt.Errorf("unsupported IP source %q", source)
	}
}

func detectInterface(name, ipVersion string) (string, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return "", fmt.Errorf("list interfaces: %w", err)
	}
	for _, iface := range interfaces {
		if name != "" && iface.Name != name {
			continue
		}
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipNet.IP
			if !validAddress(ip, ipVersion) {
				continue
			}
			return ip.String(), nil
		}
	}
	return "", fmt.Errorf("no %s address found on interface %q", ipVersion, name)
}

func (d *Detector) detectAPI(ctx context.Context, url, ipVersion string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", fmt.Errorf("build IP request: %w", err)
	}
	req.Header.Set("Accept", "text/plain, application/json")
	resp, err := d.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch IP: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("IP endpoint returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return "", fmt.Errorf("read IP response: %w", err)
	}

	if ip := ipFromJSON(body, ipVersion); ip != "" {
		return ip, nil
	}
	for _, token := range ipToken.FindAllString(string(body), -1) {
		if ip := net.ParseIP(strings.Trim(token, ".,;\"' ")); ip != nil && validAddress(ip, ipVersion) {
			return ip.String(), nil
		}
	}
	return "", fmt.Errorf("no %s address found in IP response", ipVersion)
}

func ipFromJSON(body []byte, ipVersion string) string {
	var value any
	if err := json.Unmarshal(body, &value); err != nil {
		return ""
	}
	var walk func(any) string
	walk = func(node any) string {
		switch typed := node.(type) {
		case string:
			if ip := net.ParseIP(strings.TrimSpace(typed)); ip != nil && validAddress(ip, ipVersion) {
				return ip.String()
			}
		case map[string]any:
			for _, child := range typed {
				if found := walk(child); found != "" {
					return found
				}
			}
		case []any:
			for _, child := range typed {
				if found := walk(child); found != "" {
					return found
				}
			}
		}
		return ""
	}
	return walk(value)
}

func validAddress(ip net.IP, ipVersion string) bool {
	if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() {
		return false
	}
	if !ip.IsGlobalUnicast() {
		return false
	}
	switch ipVersion {
	case "ipv4":
		return ip.To4() != nil
	case "ipv6":
		return ip.To4() == nil && ip.To16() != nil
	default:
		return false
	}
}
