package api

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/golang-jwt/jwt/v5"
	"github.com/labstack/echo/v5"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
)

const (
	authClaimsContextKey = "auth_claims"
	wsClaimsContextKey   = "ws_claims"
)

var (
	errNotInitialized = errors.New("admin not initialized")
	errSessionInvalid = errors.New("session invalid")
)

// Auth owns administrator initialization, login, JWT validation and session
// revocation.
type Auth struct {
	db       *gorm.DB
	secret   []byte
	log      *slog.Logger
	security *SecurityStore

	dummyHash []byte
	guard     *loginGuard
	tickets   *wsTicketStore

	setupMu sync.Mutex
	stateMu sync.RWMutex
	state   model.AuthState
}

type authClaims struct {
	Username   string `json:"username"`
	Generation string `json:"gen"`
	jwt.RegisteredClaims
}

func NewAuth(db *gorm.DB, secret []byte, log *slog.Logger, security *SecurityStore) *Auth {
	state, err := model.LoadAuthState(db)
	if err != nil {
		log.Error("load admin auth state", "error", err)
	}
	dummy, err := bcrypt.GenerateFromPassword([]byte("starm-edge-dummy-password"), bcrypt.DefaultCost)
	if err != nil {
		log.Error("prepare dummy password hash", "error", err)
	}
	return &Auth{
		db:        db,
		secret:    secret,
		log:       log,
		security:  security,
		dummyHash: dummy,
		guard:     newLoginGuard(),
		tickets:   newWSTicketStore(),
		state:     state,
	}
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type setupRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type renameRequest struct {
	CurrentPassword string `json:"current_password"`
	Username        string `json:"username"`
}

type loginResponse struct {
	Token     string    `json:"token"`
	Username  string    `json:"username"`
	ExpiresAt time.Time `json:"expires_at"`
}

type rotateResponse struct {
	Token     string    `json:"token"`
	Username  string    `json:"username"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Status reports whether the first-run setup has been completed.
func (a *Auth) Status(c *echo.Context) error {
	initialized, _ := a.currentState()
	return ok(c, map[string]bool{"initialized": initialized})
}

// Setup creates the administrator account exactly once.
func (a *Auth) Setup(c *echo.Context) error {
	var req setupRequest
	if err := c.Bind(&req); err != nil {
		return fail(c, http.StatusBadRequest, "请求体格式无效")
	}
	username, err := normalizeAdminUsername(req.Username)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	if err := validateAdminPassword(req.Password); err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}

	a.setupMu.Lock()
	defer a.setupMu.Unlock()

	if initialized, _ := a.currentState(); initialized {
		return fail(c, http.StatusConflict, "已完成初始化，请直接登录")
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		return fail(c, http.StatusInternalServerError, "密码加密失败")
	}
	generation, err := model.NewSessionGeneration()
	if err != nil {
		return fail(c, http.StatusInternalServerError, "初始化管理员账户失败")
	}

	err = a.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&model.SystemConfig{Key: model.AdminUsernameKey, Value: username}).Error; err != nil {
			return err
		}
		if err := tx.Save(&model.SystemConfig{Key: model.AdminPasswordKey, Value: string(hash)}).Error; err != nil {
			return err
		}
		if err := tx.Save(&model.SystemConfig{Key: model.AuthInitializedKey, Value: "true"}).Error; err != nil {
			return err
		}
		return tx.Save(&model.SystemConfig{Key: model.AuthSessionGenerationKey, Value: generation}).Error
	})
	if err != nil {
		a.log.Error("initialize admin account", "error", err)
		return fail(c, http.StatusInternalServerError, "初始化管理员账户失败")
	}

	a.setState(true, generation)
	token, expires, err := a.signToken(username, generation)
	if err != nil {
		return fail(c, http.StatusInternalServerError, "签发登录令牌失败")
	}
	a.log.Warn("admin account initialized", "ip", c.RealIP(), "username", username)
	return ok(c, loginResponse{Token: token, Username: username, ExpiresAt: expires})
}

// Login validates the single administrator credential.
func (a *Auth) Login(c *echo.Context) error {
	var req loginRequest
	if err := c.Bind(&req); err != nil {
		return fail(c, http.StatusBadRequest, "请求体格式无效")
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" || req.Password == "" {
		return fail(c, http.StatusBadRequest, "请输入用户名和密码")
	}

	if initialized, _ := a.currentState(); !initialized {
		return fail(c, http.StatusConflict, "尚未完成初始化，请先创建管理员账户")
	}

	ip := c.RealIP()
	settings := a.security.Get()
	if retry := a.guard.Locked(ip, settings.LoginLockMinutes); retry > 0 {
		setRetryAfter(c, retry)
		a.log.Warn("admin login blocked by lockout", "ip", ip, "retry_after", retry.String())
		return fail(c, http.StatusTooManyRequests, lockoutMessage(retry))
	}

	username, err := model.GetSetting(a.db, model.AdminUsernameKey)
	if err != nil {
		return fail(c, http.StatusInternalServerError, "读取管理员账户失败")
	}
	hash, err := model.GetSetting(a.db, model.AdminPasswordKey)
	if err != nil {
		return fail(c, http.StatusInternalServerError, "读取管理员账户失败")
	}
	if username == "" || hash == "" {
		a.log.Error("admin account is inconsistent", "ip", ip)
		return fail(c, http.StatusInternalServerError, "管理员账户不可用，请使用 --reset-admin 重新初始化")
	}

	usernameOK := req.Username == username
	passwordErr := bcrypt.CompareHashAndPassword([]byte(hash), []byte(req.Password))
	if !usernameOK {
		// Keep the username check from becoming a timing oracle.
		if len(a.dummyHash) > 0 {
			_ = bcrypt.CompareHashAndPassword(a.dummyHash, []byte(req.Password))
		}
	}
	if !usernameOK || passwordErr != nil {
		locked, retry := a.guard.Fail(ip, settings.LoginMaxAttempts, settings.LoginLockMinutes)
		a.log.Warn("admin login failed", "ip", ip, "locked", locked)
		if locked {
			setRetryAfter(c, retry)
			return fail(c, http.StatusTooManyRequests, lockoutMessage(retry))
		}
		return fail(c, http.StatusUnauthorized, "用户名或密码错误")
	}

	a.guard.Reset(ip)
	_, generation := a.currentState()
	token, expires, err := a.signToken(username, generation)
	if err != nil {
		return fail(c, http.StatusInternalServerError, "签发登录令牌失败")
	}
	a.log.Info("admin login succeeded", "ip", ip, "username", username)
	return ok(c, loginResponse{Token: token, Username: username, ExpiresAt: expires})
}

// Me returns the current account identity.
func (a *Auth) Me(c *echo.Context) error {
	claims, found := claimsFromContext(c)
	if !found {
		return fail(c, http.StatusUnauthorized, "需要登录")
	}
	var expiresAt time.Time
	if claims.ExpiresAt != nil {
		expiresAt = claims.ExpiresAt.Time
	}
	return ok(c, map[string]any{"username": claims.Username, "expires_at": expiresAt})
}

// Rename changes the administrator account name and rotates the session.
func (a *Auth) Rename(c *echo.Context) error {
	var req renameRequest
	if err := c.Bind(&req); err != nil {
		return fail(c, http.StatusBadRequest, "请求体格式无效")
	}
	username, err := normalizeAdminUsername(req.Username)
	if err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	claims, found := claimsFromContext(c)
	if !found {
		return fail(c, http.StatusUnauthorized, "需要登录")
	}
	if username == claims.Username {
		return fail(c, http.StatusBadRequest, "新用户名与当前用户名相同")
	}
	matches, err := a.currentPasswordMatches(req.CurrentPassword)
	if err != nil {
		return fail(c, http.StatusInternalServerError, "读取管理员账户失败")
	}
	if !matches {
		return fail(c, http.StatusUnauthorized, "当前密码不正确")
	}

	generation, err := model.NewSessionGeneration()
	if err != nil {
		return fail(c, http.StatusInternalServerError, "更新管理员账户失败")
	}
	err = a.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&model.SystemConfig{Key: model.AdminUsernameKey, Value: username}).Error; err != nil {
			return err
		}
		return tx.Save(&model.SystemConfig{Key: model.AuthSessionGenerationKey, Value: generation}).Error
	})
	if err != nil {
		a.log.Error("rename admin account", "error", err)
		return fail(c, http.StatusInternalServerError, "更新管理员账户失败")
	}

	a.setState(true, generation)
	token, expires, err := a.signToken(username, generation)
	if err != nil {
		return fail(c, http.StatusInternalServerError, "签发登录令牌失败")
	}
	a.log.Warn("admin username changed", "ip", c.RealIP(), "username", username)
	return ok(c, rotateResponse{Token: token, Username: username, ExpiresAt: expires})
}

type passwordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

// ChangePassword updates the password and rotates the session.
func (a *Auth) ChangePassword(c *echo.Context) error {
	var req passwordRequest
	if err := c.Bind(&req); err != nil {
		return fail(c, http.StatusBadRequest, "请求体格式无效")
	}
	claims, found := claimsFromContext(c)
	if !found {
		return fail(c, http.StatusUnauthorized, "需要登录")
	}
	if err := validateAdminPassword(req.NewPassword); err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	matches, err := a.currentPasswordMatches(req.CurrentPassword)
	if err != nil {
		return fail(c, http.StatusInternalServerError, "读取管理员账户失败")
	}
	if !matches {
		return fail(c, http.StatusUnauthorized, "当前密码不正确")
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		return fail(c, http.StatusInternalServerError, "密码加密失败")
	}
	generation, err := model.NewSessionGeneration()
	if err != nil {
		return fail(c, http.StatusInternalServerError, "保存密码失败")
	}
	err = a.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&model.SystemConfig{Key: model.AdminPasswordKey, Value: string(hash)}).Error; err != nil {
			return err
		}
		return tx.Save(&model.SystemConfig{Key: model.AuthSessionGenerationKey, Value: generation}).Error
	})
	if err != nil {
		a.log.Error("change admin password", "error", err)
		return fail(c, http.StatusInternalServerError, "保存密码失败")
	}

	a.setState(true, generation)
	token, expires, err := a.signToken(claims.Username, generation)
	if err != nil {
		return fail(c, http.StatusInternalServerError, "签发登录令牌失败")
	}
	a.log.Warn("admin password changed", "ip", c.RealIP(), "username", claims.Username)
	return ok(c, map[string]any{"updated": true, "token": token, "expires_at": expires})
}

// LogoutAll revokes every issued token.
func (a *Auth) LogoutAll(c *echo.Context) error {
	generation, err := model.NewSessionGeneration()
	if err != nil {
		return fail(c, http.StatusInternalServerError, "退出所有设备失败")
	}
	if err := model.SetSetting(a.db, model.AuthSessionGenerationKey, generation); err != nil {
		return fail(c, http.StatusInternalServerError, "退出所有设备失败")
	}
	a.setState(true, generation)
	a.log.Warn("all admin sessions revoked", "ip", c.RealIP())
	return ok(c, map[string]bool{"updated": true})
}

// WSTicket issues a one-time ticket for the WebSocket upgrade request.
func (a *Auth) WSTicket(c *echo.Context) error {
	claims, found := claimsFromContext(c)
	if !found {
		return fail(c, http.StatusUnauthorized, "需要登录")
	}
	ticket, ttl, err := a.tickets.Issue(claims.Username, claims.Generation, a.sessionDeadline(claims))
	if err != nil {
		return fail(c, http.StatusUnauthorized, "登录已失效，请重新登录")
	}
	return ok(c, map[string]any{"ticket": ticket, "expires_in": int(ttl.Seconds())})
}

// Middleware validates the bearer token on every secured request.
func (a *Auth) Middleware(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		raw := bearerToken(c.Request())
		if raw == "" {
			return fail(c, http.StatusUnauthorized, "需要登录")
		}
		claims, err := a.validateToken(raw)
		if err != nil {
			return fail(c, http.StatusUnauthorized, "登录已失效，请重新登录")
		}
		c.Set(authClaimsContextKey, claims)
		c.Set("username", claims.Username)
		return next(c)
	}
}

// ConsumeWSTicket validates and consumes a WebSocket ticket.
func (a *Auth) ConsumeWSTicket(ticket string) (wsTicketClaims, bool) {
	claims, ok := a.tickets.Consume(ticket)
	if !ok {
		return wsTicketClaims{}, false
	}
	if !a.SessionValid(claims.Generation, claims.Expires) {
		return wsTicketClaims{}, false
	}
	return claims, true
}

// SessionValid reports whether a WebSocket session is still allowed.
func (a *Auth) SessionValid(generation string, expires time.Time) bool {
	initialized, current := a.currentState()
	return initialized && generation == current && current != "" && time.Now().Before(expires)
}

func (a *Auth) validateToken(raw string) (*authClaims, error) {
	claims := &authClaims{}
	token, err := jwt.ParseWithClaims(raw, claims, func(token *jwt.Token) (any, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, errors.New("unexpected signing method")
		}
		return a.secret, nil
	})
	if err != nil || !token.Valid || claims.ExpiresAt == nil || claims.IssuedAt == nil {
		return nil, errSessionInvalid
	}
	initialized, generation := a.currentState()
	if !initialized {
		return nil, errNotInitialized
	}
	if claims.Generation == "" || claims.Generation != generation {
		return nil, errSessionInvalid
	}
	now := time.Now()
	if now.After(claims.ExpiresAt.Time) {
		return nil, errSessionInvalid
	}
	ttl := time.Duration(a.security.Get().TokenTTLMinutes) * time.Minute
	if now.After(claims.IssuedAt.Time.Add(ttl)) {
		return nil, errSessionInvalid
	}
	return claims, nil
}

func (a *Auth) signToken(username, generation string) (string, time.Time, error) {
	if generation == "" {
		return "", time.Time{}, errors.New("missing session generation")
	}
	now := time.Now()
	ttl := time.Duration(a.security.Get().TokenTTLMinutes) * time.Minute
	expires := now.Add(ttl)
	claims := authClaims{
		Username:   username,
		Generation: generation,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   username,
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now.Add(-time.Minute)),
			ExpiresAt: jwt.NewNumericDate(expires),
		},
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(a.secret)
	if err != nil {
		return "", time.Time{}, err
	}
	return token, expires, nil
}

func (a *Auth) sessionDeadline(claims *authClaims) time.Time {
	ttl := time.Duration(a.security.Get().TokenTTLMinutes) * time.Minute
	deadline := claims.IssuedAt.Time.Add(ttl)
	if claims.ExpiresAt != nil && claims.ExpiresAt.Time.Before(deadline) {
		deadline = claims.ExpiresAt.Time
	}
	return deadline
}

func (a *Auth) currentPasswordMatches(current string) (bool, error) {
	hash, err := model.GetSetting(a.db, model.AdminPasswordKey)
	if err != nil {
		return false, err
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(current)) == nil, nil
}

func (a *Auth) currentState() (bool, string) {
	a.stateMu.RLock()
	defer a.stateMu.RUnlock()
	return a.state.Initialized, a.state.Generation
}

func (a *Auth) setState(initialized bool, generation string) {
	a.stateMu.Lock()
	a.state = model.AuthState{Initialized: initialized, Generation: generation}
	a.stateMu.Unlock()
}

func claimsFromContext(c *echo.Context) (*authClaims, bool) {
	claims, ok := c.Get(authClaimsContextKey).(*authClaims)
	return claims, ok
}

func normalizeAdminUsername(raw string) (string, error) {
	username := strings.TrimSpace(raw)
	if len(username) < 3 || len(username) > 18 {
		return "", errors.New("用户名长度必须在 3 到 18 个字符之间")
	}
	for index, char := range username {
		if !isUsernameChar(char) {
			return "", errors.New("用户名只能包含字母、数字和 “. _ -”")
		}
		if (index == 0 || index == len(username)-1) && !isASCIIAlnum(byte(char)) {
			return "", errors.New("用户名必须以字母或数字开头和结尾")
		}
	}
	return username, nil
}

func validateAdminPassword(password string) error {
	if !utf8.ValidString(password) {
		return errors.New("密码包含无效字符")
	}
	length := utf8.RuneCountInString(password)
	if length < 6 {
		return errors.New("密码至少需要 6 个字符")
	}
	if length > 18 {
		return errors.New("密码不能超过 18 个字符")
	}
	for _, char := range password {
		if !isCredentialChar(char) {
			return errors.New("密码只能包含字母、数字和标点符号")
		}
	}
	return nil
}

// isUsernameChar 判断字符是否为字母、数字或 . _ -。
func isUsernameChar(char rune) bool {
	return (char >= 'a' && char <= 'z') ||
		(char >= 'A' && char <= 'Z') ||
		(char >= '0' && char <= '9') ||
		char == '.' || char == '_' || char == '-'
}

// isCredentialChar 判断字符是否为字母、数字或 ASCII 标点。
func isCredentialChar(char rune) bool {
	return (char >= 'a' && char <= 'z') ||
		(char >= 'A' && char <= 'Z') ||
		(char >= '0' && char <= '9') ||
		(char >= '!' && char <= '/') ||
		(char >= ':' && char <= '@') ||
		(char >= '[' && char <= '`') ||
		(char >= '{' && char <= '~')
}

func setRetryAfter(c *echo.Context, retry time.Duration) {
	seconds := int(retry.Seconds())
	if retry%time.Second != 0 {
		seconds++
	}
	if seconds < 1 {
		seconds = 1
	}
	c.Response().Header().Set("Retry-After", strconv.Itoa(seconds))
}

func lockoutMessage(retry time.Duration) string {
	minutes := int(retry.Minutes())
	if retry%time.Minute != 0 {
		minutes++
	}
	if minutes < 1 {
		minutes = 1
	}
	return fmt.Sprintf("登录失败次数过多，请在 %d 分钟后重试", minutes)
}

func isASCIIAlnum(char byte) bool {
	return (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') || (char >= '0' && char <= '9')
}

func bearerToken(r *http.Request) string {
	header := r.Header.Get("Authorization")
	if header == "" {
		return ""
	}
	parts := strings.SplitN(header, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return strings.TrimSpace(parts[1])
}
