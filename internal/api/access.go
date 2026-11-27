package api

import (
	"fmt"
	"html"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/labstack/echo/v5"
)

type accessLogLimiter struct {
	mu   sync.Mutex
	last map[string]time.Time
	now  func() time.Time
}

func newAccessLogLimiter() *accessLogLimiter {
	return &accessLogLimiter{last: make(map[string]time.Time), now: time.Now}
}

func (l *accessLogLimiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if previous, ok := l.last[ip]; ok && now.Sub(previous) < time.Minute {
		return false
	}
	l.last[ip] = now
	if len(l.last) > 4096 {
		for key, stamp := range l.last {
			if now.Sub(stamp) > 5*time.Minute {
				delete(l.last, key)
			}
		}
	}
	return true
}

// accessGuard enforces the admin console source policy for every request,
// including the setup wizard, static assets and WebSocket upgrades.
func (s *Server) accessGuard(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		raw := c.RealIP()
		addr, err := netip.ParseAddr(raw)
		if err == nil && s.security.Allows(addr) {
			return next(c)
		}
		if s.accessLogs.allow(raw) {
			s.log.Warn("admin access denied by source policy",
				"ip", raw,
				"path", c.Request().URL.Path,
				"parse_error", err != nil)
		}
		if strings.HasPrefix(c.Request().URL.Path, "/api/") {
			return fail(c, http.StatusForbidden, "管理控制台仅允许内网访问")
		}
		return c.HTML(http.StatusForbidden, blockedPageHTML(raw))
	}
}

func blockedPageHTML(ip string) string {
	display := html.EscapeString(ip)
	return fmt.Sprintf(`<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<title>访问受限 · StarM-Edge</title>
</head>
<body style="margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;background:#f5f6f8;color:#111317;font-family:system-ui,-apple-system,'PingFang SC','Noto Sans SC',sans-serif">
<main style="max-width:28rem;margin:1.5rem;padding:1.75rem;border:1px solid #e6e8ec;border-radius:14px;background:#fff">
  <p style="margin:0 0 .5rem;font-size:12px;color:#5b6472">StarM-Edge 管理控制台</p>
  <h1 style="margin:0 0 .75rem;font-size:18px;letter-spacing:-.01em">仅允许内网访问</h1>
  <p style="margin:0 0 1rem;font-size:13px;line-height:1.7;color:#5b6472">
    当前来源地址 <span style="font-family:ui-monospace,Menlo,monospace">%s</span> 不在允许范围内。
    请在家庭局域网内访问，或由管理员在「设置 → 访问设置」中调整允许外网访问或额外允许网段。
  </p>
  <p style="margin:0;font-size:12px;line-height:1.6;color:#8a93a3">
    如果你正在通过公网完成首次初始化，请使用 --admin-allow-public 启动服务。
  </p>
</main>
</body>
</html>`, display)
}
