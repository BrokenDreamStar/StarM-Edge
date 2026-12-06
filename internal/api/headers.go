package api

import (
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"
)

const baseCSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data:; font-src 'self'; object-src 'none'; base-uri 'self'; " +
	"frame-ancestors 'none'; form-action 'self'"

// securityHeaders applies the console-wide hardening headers. The CSP stays
// strict for scripts; inline styles remain allowed because the UI positions a
// few elements with dynamic style attributes.
func (s *Server) securityHeaders(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		header := c.Response().Header()
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("X-Frame-Options", "DENY")
		header.Set("Referrer-Policy", "no-referrer")
		header.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")

		csp := baseCSP
		if host := safeHost(requestHost(c.Request())); host != "" {
			csp += "; connect-src 'self' ws://" + host + " wss://" + host
		} else {
			csp += "; connect-src 'self'"
		}
		header.Set("Content-Security-Policy", csp)

		if strings.HasPrefix(c.Request().URL.Path, "/api/") {
			header.Set("Cache-Control", "no-store")
		}
		if s.cfg.AdminTLSCert != "" {
			header.Set("Strict-Transport-Security", "max-age=15552000")
		}
		return next(c)
	}
}

// requestHost is the authority the browser used to reach the console. A gateway
// rule that reverse-proxies the console itself rewrites Host to the upstream
// address, so the original Host travels in X-Forwarded-Host. Browsers never
// send that header themselves and the gateway always overwrites it with the
// Host it received, which makes it as trustworthy as Host for origin checks.
func requestHost(r *http.Request) string {
	if forwarded := r.Header.Get("X-Forwarded-Host"); forwarded != "" {
		return forwarded
	}
	return r.Host
}

func safeHost(host string) string {
	if host == "" || strings.ContainsAny(host, " \t\r\n;'\",") {
		return ""
	}
	for _, char := range host {
		allowed := (char >= 'a' && char <= 'z') ||
			(char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') ||
			char == '.' || char == ':' || char == '-' || char == '_' ||
			char == '[' || char == ']'
		if !allowed {
			return ""
		}
	}
	return host
}
