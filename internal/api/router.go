package api

import (
	"errors"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
	"gorm.io/gorm"

	starmedge "github.com/BrokenDreamStar/StarM-Edge"
	"github.com/BrokenDreamStar/StarM-Edge/internal/config"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/bus"
	cryptoutil "github.com/BrokenDreamStar/StarM-Edge/internal/pkg/crypto"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/logger"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/version"
	adminconsole "github.com/BrokenDreamStar/StarM-Edge/internal/service/admin"
	certmanager "github.com/BrokenDreamStar/StarM-Edge/internal/service/cert"
	"github.com/BrokenDreamStar/StarM-Edge/internal/service/ddns"
	"github.com/BrokenDreamStar/StarM-Edge/internal/service/tunnel"
	"github.com/BrokenDreamStar/StarM-Edge/internal/sysinfo"
	"github.com/BrokenDreamStar/StarM-Edge/internal/updater"
)

// Server wires the REST API, WebSocket log stream and embedded frontend.
type Server struct {
	cfg     *config.Config
	db      *gorm.DB
	events  *bus.EventBus
	log     *slog.Logger
	logs    *logger.Buffer
	cipher  *cryptoutil.Cipher
	certs   *certmanager.Manager
	ddns    *ddns.Manager
	tunnels *tunnel.Manager
	sysInfo *sysinfo.Collector
	updater *updater.Manager

	auth       *Auth
	security   *SecurityStore
	adminCtl   *adminconsole.Controller
	accessLogs *accessLogLimiter
	echo       *echo.Echo
	frontend   http.FileSystem
	started    time.Time
	backupMu   sync.Mutex
}

func NewServer(
	cfg *config.Config,
	db *gorm.DB,
	events *bus.EventBus,
	log *slog.Logger,
	logs *logger.Buffer,
	cipher *cryptoutil.Cipher,
	certs *certmanager.Manager,
	ddnsManager *ddns.Manager,
	tunnelManager *tunnel.Manager,
	sysInfo *sysinfo.Collector,
	updateManager *updater.Manager,
	jwtSecret []byte,
) *Server {
	started := time.Now()
	security := NewSecurityStore(db, log, cfg.AdminAllowPublic)
	s := &Server{
		cfg:        cfg,
		db:         db,
		events:     events,
		log:        log,
		logs:       logs,
		cipher:     cipher,
		certs:      certs,
		ddns:       ddnsManager,
		tunnels:    tunnelManager,
		sysInfo:    sysInfo,
		updater:    updateManager,
		auth:       NewAuth(db, jwtSecret, log, security),
		security:   security,
		accessLogs: newAccessLogLimiter(),
		frontend:   starmedge.GetFrontendFS(),
		started:    started,
	}
	s.echo = echo.New()
	s.echo.Logger = log
	s.echo.HTTPErrorHandler = s.handleError
	// 顺序敏感：先写安全响应头，再做来源校验，最后限制请求体。
	s.echo.Use(s.securityHeaders)
	s.echo.Use(s.accessGuard)
	s.echo.Use(bodyLimitMiddleware(1<<20, map[string]int64{
		"/api/v1/settings/import": 16 << 20,
	}))
	s.registerRoutes()
	return s
}

func (s *Server) Handler() *echo.Echo { return s.echo }

// SetAdminController wires the management console listener so access settings
// can display and hot-swap its port.
func (s *Server) SetAdminController(controller *adminconsole.Controller) {
	s.adminCtl = controller
}

func (s *Server) registerRoutes() {
	api := s.echo.Group("/api/v1")
	api.GET("/health", func(c *echo.Context) error {
		return ok(c, map[string]any{
			"status":  "ok",
			"version": version.Version,
			"release": version.Current().Tag,
		})
	})
	api.GET("/auth/status", s.auth.Status)
	api.POST("/auth/login", s.auth.Login, rateLimited(credentialLimiter()))
	api.POST("/auth/setup", s.auth.Setup, rateLimited(credentialLimiter()))

	secured := api.Group("")
	secured.Use(s.auth.Middleware)
	secured.GET("/auth/me", s.auth.Me)
	secured.POST("/auth/ws-ticket", s.auth.WSTicket, rateLimited(ticketLimiter()))
	secured.PUT("/auth/username", s.auth.Rename, rateLimited(sensitiveLimiter()))
	secured.PUT("/auth/password", s.auth.ChangePassword, rateLimited(sensitiveLimiter()))
	secured.POST("/auth/logout-all", s.auth.LogoutAll)
	secured.GET("/settings/security", s.getSecuritySettings)
	secured.PUT("/settings/security", s.updateSecuritySettings)
	secured.PUT("/settings/admin-port", s.updateAdminPort, rateLimited(sensitiveLimiter()))
	secured.GET("/settings/backup", s.exportBackup)
	secured.POST("/settings/import", s.importBackup, rateLimited(sensitiveLimiter()))
	secured.GET("/dashboard/stats", s.dashboardStats)
	secured.GET("/system/info", s.systemInfo)
	secured.GET("/system/update/check", s.checkUpdate, rateLimited(sensitiveLimiter()))
	secured.GET("/system/update/status", s.updateStatus)
	secured.POST("/system/update/apply", s.applyUpdate, rateLimited(sensitiveLimiter()))

	secured.GET("/providers", s.listProviders)
	secured.POST("/providers", s.createProvider)
	secured.PUT("/providers/:id", s.updateProvider)
	secured.DELETE("/providers/:id", s.deleteProvider)

	secured.GET("/gateway/hosts", s.listHosts)
	secured.POST("/gateway/hosts", s.createHost)
	secured.PUT("/gateway/hosts/:id", s.updateHost)
	secured.DELETE("/gateway/hosts/:id", s.deleteHost)
	secured.PATCH("/gateway/hosts/:id/toggle", s.toggleHost)

	secured.GET("/gateway/streams", s.listStreams)
	secured.POST("/gateway/streams", s.createStream)
	secured.PUT("/gateway/streams/:id", s.updateStream)
	secured.DELETE("/gateway/streams/:id", s.deleteStream)
	secured.PATCH("/gateway/streams/:id/toggle", s.toggleStream)

	secured.GET("/certs", s.listCertificates)
	secured.POST("/certs", s.createCertificate)
	secured.POST("/certs/:id/renew", s.renewCertificate)
	secured.DELETE("/certs/:id", s.deleteCertificate)

	secured.GET("/ddns", s.listDdns)
	secured.POST("/ddns", s.createDdns)
	secured.PUT("/ddns/:id", s.updateDdns)
	secured.DELETE("/ddns/:id", s.deleteDdns)
	secured.POST("/ddns/:id/sync", s.syncDdns)

	secured.GET("/tunnels", s.listTunnels)
	secured.POST("/tunnels", s.createTunnel)
	secured.PUT("/tunnels/:id", s.updateTunnel)
	secured.DELETE("/tunnels/:id", s.deleteTunnel)
	secured.PATCH("/tunnels/:id/toggle", s.toggleTunnel)

	// WebSocket 使用一次性票据鉴权，长期令牌不进入 URL。
	api.GET("/ws/logs", s.wsAuth(s.logStream))
	api.GET("/ws/tunnels", s.wsAuth(s.tunnelStatusStream))
	api.GET("/ws/events", s.wsAuth(s.resourceStream))

	s.echo.RouteNotFound("/*", s.serveFrontend)
}

func (s *Server) wsAuth(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		claims, ok := s.auth.ConsumeWSTicket(c.QueryParam("ticket"))
		if !ok {
			return fail(c, http.StatusUnauthorized, "实时连接认证失败，请刷新页面后重试")
		}
		c.Set(wsClaimsContextKey, claims)
		return next(c)
	}
}

// bodyLimitMiddleware keeps the default request body cap for regular API
// calls while allowing the configuration import endpoint to accept larger
// backups (certificate chains included).
func bodyLimitMiddleware(defaultLimit int64, overrides map[string]int64) echo.MiddlewareFunc {
	defaultLimitMW := middleware.BodyLimit(defaultLimit)
	overridesMW := make(map[string]echo.MiddlewareFunc, len(overrides))
	for path, limit := range overrides {
		overridesMW[path] = middleware.BodyLimit(limit)
	}
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		defaultHandler := defaultLimitMW(next)
		overrideHandlers := make(map[string]echo.HandlerFunc, len(overridesMW))
		for path, mw := range overridesMW {
			overrideHandlers[path] = mw(next)
		}
		return func(c *echo.Context) error {
			if handler, ok := overrideHandlers[c.Request().URL.Path]; ok {
				return handler(c)
			}
			return defaultHandler(c)
		}
	}
}

func rateLimited(store middleware.RateLimiterStore) echo.MiddlewareFunc {
	return middleware.RateLimiterWithConfig(middleware.RateLimiterConfig{
		Store: store,
		DenyHandler: func(c *echo.Context, identifier string, err error) error {
			c.Response().Header().Set("Retry-After", "60")
			return fail(c, http.StatusTooManyRequests, "请求过于频繁，请稍后重试")
		},
	})
}

func credentialLimiter() middleware.RateLimiterStore {
	return middleware.NewRateLimiterMemoryStoreWithConfig(middleware.RateLimiterMemoryStoreConfig{
		Rate:      10.0 / 60.0,
		Burst:     5,
		ExpiresIn: 10 * time.Minute,
	})
}

func sensitiveLimiter() middleware.RateLimiterStore {
	return middleware.NewRateLimiterMemoryStoreWithConfig(middleware.RateLimiterMemoryStoreConfig{
		Rate:      20.0 / 60.0,
		Burst:     5,
		ExpiresIn: 10 * time.Minute,
	})
}

func ticketLimiter() middleware.RateLimiterStore {
	return middleware.NewRateLimiterMemoryStoreWithConfig(middleware.RateLimiterMemoryStoreConfig{
		Rate:      60.0 / 60.0,
		Burst:     10,
		ExpiresIn: 10 * time.Minute,
	})
}

func (s *Server) handleError(c *echo.Context, err error) {
	if c.Response().Header().Get("Content-Type") == "application/json" {
		return
	}
	status := http.StatusInternalServerError
	message := "服务器内部错误"
	var httpErr *echo.HTTPError
	switch {
	case errors.As(err, &httpErr):
		status = httpErr.Code
		if httpErr.Message != "" {
			message = httpErr.Message
		}
	case errors.Is(err, echo.ErrNotFound):
		status = http.StatusNotFound
		message = "接口不存在"
	case errors.Is(err, echo.ErrMethodNotAllowed):
		status = http.StatusMethodNotAllowed
		message = "请求方法不允许"
	case errors.Is(err, echo.ErrUnauthorized):
		status = http.StatusUnauthorized
		message = "需要登录"
	}
	if status >= 500 {
		s.log.Error("API request failed", "method", c.Request().Method, "path", c.Request().URL.Path, "error", err)
	}
	_ = c.JSON(status, Response{Code: status, Message: message, Data: nil})
}

func (s *Server) serveFrontend(c *echo.Context) error {
	request := c.Request()
	if strings.HasPrefix(request.URL.Path, "/api/") || request.URL.Path == "/api" {
		return fail(c, http.StatusNotFound, "endpoint 接口不存在")
	}
	if request.Method != http.MethodGet && request.Method != http.MethodHead {
		return fail(c, http.StatusMethodNotAllowed, "请求方法不允许")
	}

	clean := path.Clean("/" + request.URL.Path)
	rel := strings.TrimPrefix(clean, "/")
	if rel == "" {
		rel = "index.html"
	}
	if s.frontendFileExists(rel) {
		return s.serveEmbedded(c, rel, strings.HasPrefix(rel, "assets/"))
	}
	if s.frontendFileExists(path.Join(rel, "index.html")) {
		return s.serveEmbedded(c, path.Join(rel, "index.html"), false)
	}
	return s.serveEmbedded(c, "index.html", false)
}

func (s *Server) frontendFileExists(name string) bool {
	file, err := s.frontend.Open(name)
	if err != nil {
		return false
	}
	defer file.Close()
	info, err := file.Stat()
	return err == nil && !info.IsDir()
}

func (s *Server) serveEmbedded(c *echo.Context, name string, immutable bool) error {
	file, err := s.frontend.Open(name)
	if err != nil {
		return fail(c, http.StatusNotFound, "frontend asset 接口不存在")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.IsDir() {
		return fail(c, http.StatusNotFound, "frontend asset 接口不存在")
	}
	header := c.Response().Header()
	if immutable {
		header.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		header.Set("Cache-Control", "no-cache")
	}
	header.Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(c.Response(), c.Request(), info.Name(), info.ModTime(), file)
	return nil
}
