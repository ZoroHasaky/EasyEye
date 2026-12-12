package auth

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"easyeye/internal/apierr"
	"easyeye/internal/db"
	"easyeye/internal/db/store"
	"easyeye/internal/secrets"
)

// 设置项
const (
	SettingServerName = "server.name"
	SettingTimezone   = "home.timezone"
	SettingSetupAt    = "setup.completed_at"

	DefaultServerName = "易家看"
)

// 会话有效期（docs/04 §4.3）
const (
	webSessionTTL     = 7 * 24 * time.Hour
	webRememberTTL    = 30 * 24 * time.Hour
	androidAccessTTL  = time.Hour
	androidSessionTTL = 90 * 24 * time.Hour
	// 已轮换的刷新令牌在这段时间内再次出现，按网络重试处理
	refreshGrace = 60 * time.Second
	// 最后活跃时间最多每 5 分钟写一次数据库
	touchInterval = 5 * time.Minute

	maxSetupFailures = 10
)

// 客户端类型
const (
	ClientWeb     = "web"
	ClientAndroid = "android"
)

// 业务错误码，见 docs/03 §9.1
var (
	ErrAlreadySetup       = apierr.New(http.StatusConflict, "already_setup", "server is already set up")
	ErrSetupCodeInvalid   = apierr.New(http.StatusBadRequest, "setup_code_invalid", "invalid setup code")
	ErrSetupCodeLocked    = apierr.New(http.StatusForbidden, "setup_code_locked", "too many wrong setup codes; restart the container to get a new one")
	ErrInvalidCredentials = apierr.New(http.StatusUnauthorized, "invalid_credentials", "wrong username or password")
	ErrInvalidUsername    = apierr.New(http.StatusBadRequest, "invalid_username", "username must be 3-32 characters: a-z, 0-9, '.', '_' or '-'")
	ErrUnauthorized       = apierr.New(http.StatusUnauthorized, apierr.CodeUnauthorized, "not logged in or session expired")
)

var usernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,31}$`)

// NormalizeUsername 返回小写、去掉首尾空白的用户名。不合法时返回 ErrInvalidUsername。
func NormalizeUsername(s string) (string, error) {
	u := strings.ToLower(strings.TrimSpace(s))
	if !usernamePattern.MatchString(u) {
		return "", ErrInvalidUsername
	}
	return u, nil
}

type Service struct {
	db      *db.DB
	q       *store.Queries
	hasher  *Hasher
	limiter *loginLimiter
	secrets *secrets.Store
	log     *slog.Logger
	now     func() time.Time
	sleep   func(ctx context.Context, d time.Duration)

	initialized atomic.Bool

	setupMu       sync.Mutex
	setupCode     string
	setupFailures int

	onUsersChanged OnUsersChanged
}

func NewService(d *db.DB, sec *secrets.Store, log *slog.Logger) *Service {
	return newService(d, sec, log, time.Now)
}

func newService(d *db.DB, sec *secrets.Store, log *slog.Logger, now func() time.Time) *Service {
	return &Service{db: d, q: d.Queries(), hasher: NewHasher(), limiter: newLoginLimiter(now), secrets: sec, log: log, now: now, sleep: sleepCtx}
}

func sleepCtx(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
	case <-ctx.Done():
	}
}

// Init 判断服务器是否已初始化。尚未初始化时生成新的初始化码并返回，由调用方打印到日志（docs/04 §3）。
func (s *Service) Init(ctx context.Context) (setupCode string, err error) {
	n, err := s.q.CountAdmins(ctx)
	if err != nil {
		return "", err
	}
	if n > 0 {
		s.initialized.Store(true)
		return "", s.secrets.RemoveSetupCode()
	}
	code, err := s.secrets.NewSetupCode()
	if err != nil {
		return "", err
	}
	s.setupMu.Lock()
	s.setupCode, s.setupFailures = code, 0
	s.setupMu.Unlock()
	return code, nil
}

func (s *Service) Initialized() bool { return s.initialized.Load() }

// SetupLocked 表示初始化码已因输错太多次作废。
func (s *Service) SetupLocked() bool {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	return s.setupFailures >= maxSetupFailures
}

type SetupRequest struct {
	Code        string
	Username    string
	DisplayName string
	Password    string
	ServerName  string
	Timezone    string
}

// Setup 校验初始化码，创建管理员，保存服务器名称和家庭时区（docs/04 §3）。
func (s *Service) Setup(ctx context.Context, req SetupRequest) error {
	if s.initialized.Load() {
		return ErrAlreadySetup
	}
	if err := s.checkSetupCode(req.Code); err != nil {
		return err
	}
	username, err := NormalizeUsername(req.Username)
	if err != nil {
		return err
	}
	display, err := cleanName(req.DisplayName, username, "displayName")
	if err != nil {
		return err
	}
	serverName, err := cleanName(req.ServerName, DefaultServerName, "serverName")
	if err != nil {
		return err
	}
	if err := checkTimezone(req.Timezone); err != nil {
		return err
	}
	if err := CheckPassword(req.Password, username); err != nil {
		return weakPassword(err)
	}
	hash, err := s.hasher.Hash(ctx, req.Password)
	if err != nil {
		return err
	}

	now := s.now()
	err = s.db.Tx(ctx, func(q *store.Queries) error {
		n, err := q.CountAdmins(ctx)
		if err != nil {
			return err
		}
		if n > 0 {
			return ErrAlreadySetup
		}
		ms := now.UnixMilli()
		if _, err := q.CreateUser(ctx, store.CreateUserParams{
			Username: username, DisplayName: display, PasswordHash: hash, Role: "admin",
			PasswordChangedAt: ms, CreatedAt: ms, UpdatedAt: ms,
		}); err != nil {
			return err
		}
		for k, v := range map[string]any{SettingServerName: serverName, SettingTimezone: req.Timezone, SettingSetupAt: ms} {
			if err := db.PutSettingWith(ctx, q, now, k, v); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.initialized.Store(true)
	s.setupMu.Lock()
	s.setupCode = ""
	s.setupMu.Unlock()
	if err := s.secrets.RemoveSetupCode(); err != nil {
		s.log.Warn("remove setup code file", "err", err)
	}
	s.log.Info("server set up", "admin", username)
	return nil
}

func (s *Service) checkSetupCode(code string) error {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	if s.setupFailures >= maxSetupFailures || s.setupCode == "" {
		return ErrSetupCodeLocked
	}
	// 用户可能输入小写或带分隔符的形式
	given := strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(code))
	if subtle.ConstantTimeCompare([]byte(given), []byte(s.setupCode)) == 1 {
		return nil
	}
	s.setupFailures++
	left := maxSetupFailures - s.setupFailures
	s.log.Warn("wrong setup code", "remaining", left)
	if left <= 0 {
		return ErrSetupCodeLocked
	}
	return ErrSetupCodeInvalid.WithDetails(map[string]any{"remainingAttempts": left})
}

func cleanName(s, fallback, field string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return fallback, nil
	}
	if utf8.RuneCountInString(s) > 32 || strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return "", apierr.BadRequest(field + " must be at most 32 characters").WithDetails(map[string]any{"field": field})
	}
	return s, nil
}

func checkTimezone(tz string) error {
	if tz == "" || tz == "Local" {
		return apierr.BadRequest("timezone is required").WithDetails(map[string]any{"field": "timezone"})
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return apierr.BadRequest("unknown timezone").WithDetails(map[string]any{"field": "timezone"})
	}
	return nil
}

func weakPassword(err error) error {
	var w *WeakPasswordError
	if errors.As(err, &w) {
		return apierr.New(http.StatusBadRequest, "weak_password", "password is too weak").WithDetails(map[string]any{"reason": w.Reason})
	}
	return err
}

type LoginRequest struct {
	Username   string
	Password   string
	Client     string
	DeviceName string
	Remember   bool
	IP         netip.Addr
}

// Tokens 是新建或刷新会话后下发给客户端的令牌。Web 只用 AccessToken（写入 Cookie）。
type Tokens struct {
	AccessToken    string
	AccessExpires  time.Time
	RefreshToken   string
	SessionExpires time.Time
	CSRFToken      string
}

type LoginResult struct {
	User   store.User
	Tokens Tokens
}

// Login 校验用户名密码并创建会话。失败时按 docs/04 §4.2 限速。
func (s *Service) Login(ctx context.Context, req LoginRequest) (LoginResult, error) {
	if req.Client != ClientWeb && req.Client != ClientAndroid {
		return LoginResult{}, apierr.BadRequest("client must be web or android").WithDetails(map[string]any{"field": "client"})
	}
	username := strings.ToLower(strings.TrimSpace(req.Username))
	key := req.IP.String() + "|" + username
	if d := s.limiter.begin(key); d > 0 {
		return LoginResult{}, rateLimited(d)
	}

	user, err := s.q.GetUserByUsername(ctx, username)
	found := err == nil && user.Disabled == 0
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		s.limiter.cancel(key)
		return LoginResult{}, err
	}
	hash := dummyHash()
	if found {
		hash = user.PasswordHash
	}
	ok, err := s.hasher.Verify(ctx, req.Password, hash)
	if err != nil {
		s.limiter.cancel(key)
		return LoginResult{}, err
	}
	if !ok || !found {
		delay, lockedNow := s.limiter.fail(key)
		if lockedNow {
			s.log.Warn("login locked", "username", username, "ip", req.IP, "minutes", int(lockDuration.Minutes()))
		}
		if delay > 0 {
			s.sleep(ctx, delay)
		}
		if lockedNow {
			return LoginResult{}, rateLimited(lockDuration)
		}
		return LoginResult{}, ErrInvalidCredentials
	}
	s.limiter.succeed(key)

	tokens, err := s.createSession(ctx, user.ID, req)
	if err != nil {
		return LoginResult{}, err
	}
	s.log.Info("login", "username", username, "client", req.Client, "ip", req.IP)
	return LoginResult{User: user, Tokens: tokens}, nil
}

func rateLimited(retryAfter time.Duration) error {
	secs := int(retryAfter.Round(time.Second).Seconds())
	return apierr.New(http.StatusTooManyRequests, apierr.CodeRateLimited, "too many failed attempts").
		WithDetails(map[string]any{"retryAfterSeconds": max(secs, 1)})
}

func (s *Service) createSession(ctx context.Context, userID int64, req LoginRequest) (Tokens, error) {
	now := s.now()
	access, accessHash := newToken()
	t := Tokens{AccessToken: access}
	var refreshHash []byte
	remember := int64(0)
	switch req.Client {
	case ClientWeb:
		ttl := webSessionTTL
		if req.Remember {
			ttl, remember = webRememberTTL, 1
		}
		t.SessionExpires = now.Add(ttl)
		t.AccessExpires = t.SessionExpires
		t.CSRFToken = csrfToken(access)
	case ClientAndroid:
		t.AccessExpires = now.Add(androidAccessTTL)
		t.SessionExpires = now.Add(androidSessionTTL)
		t.RefreshToken, refreshHash = newToken()
	}
	device := strings.TrimSpace(req.DeviceName)
	if utf8.RuneCountInString(device) > 64 {
		device = string([]rune(device)[:64])
	}
	_, err := s.q.CreateSession(ctx, store.CreateSessionParams{
		UserID: userID, ClientType: req.Client, DeviceName: device,
		AccessHash: accessHash, AccessExpiresAt: t.AccessExpires.UnixMilli(), RefreshHash: refreshHash,
		Remember: remember, Ip: req.IP.String(), LastSeenAt: now.UnixMilli(),
		ExpiresAt: t.SessionExpires.UnixMilli(), CreatedAt: now.UnixMilli(),
	})
	return t, err
}

// Principal 是已登录的请求方。
type Principal struct {
	User    store.User
	Session store.Session
	// ViaCookie 表示令牌来自 Cookie（Web），写操作需要校验 CSRF
	ViaCookie bool
	CSRFToken string
	// Renewed 不为空时，Web 会话已续期，需要重新下发 Cookie
	Renewed *Tokens
}

// Authenticate 校验访问令牌，返回请求方；令牌无效或过期时返回 ErrUnauthorized。
func (s *Service) Authenticate(ctx context.Context, token string, viaCookie bool, ip netip.Addr) (*Principal, error) {
	if token == "" {
		return nil, ErrUnauthorized
	}
	now := s.now()
	row, err := s.q.GetSessionByAccess(ctx, store.GetSessionByAccessParams{AccessHash: hashToken(token), Now: now.UnixMilli()})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	// Cookie 里的令牌只能是 Web 会话，Bearer 只能是 Android 会话
	if viaCookie != (row.Session.ClientType == ClientWeb) {
		return nil, ErrUnauthorized
	}
	p := &Principal{User: row.User, Session: row.Session, ViaCookie: viaCookie}
	if viaCookie {
		p.CSRFToken = csrfToken(token)
	}
	if now.Sub(time.UnixMilli(row.Session.LastSeenAt)) >= touchInterval || row.Session.Ip != ip.String() {
		expires := time.UnixMilli(row.Session.ExpiresAt)
		if row.Session.ClientType == ClientWeb {
			ttl := webSessionTTL
			if row.Session.Remember == 1 {
				ttl = webRememberTTL
			}
			expires = now.Add(ttl)
			p.Renewed = &Tokens{AccessToken: token, AccessExpires: expires, SessionExpires: expires, CSRFToken: p.CSRFToken}
		}
		if err := s.q.TouchSession(ctx, store.TouchSessionParams{
			LastSeenAt: now.UnixMilli(), Ip: ip.String(), ExpiresAt: expires.UnixMilli(), ID: row.Session.ID,
		}); err != nil {
			s.log.Warn("touch session", "err", err)
		}
	}
	return p, nil
}

// Refresh 用刷新令牌换取新的访问令牌和刷新令牌（只用于 Android）。
// 已轮换掉的刷新令牌在 60 秒内再次出现，按网络重试处理，正常轮换；超过 60 秒再出现，视为被盗用，注销整个会话。
func (s *Service) Refresh(ctx context.Context, refreshToken string, ip netip.Addr) (Tokens, error) {
	if refreshToken == "" {
		return Tokens{}, ErrUnauthorized
	}
	now := s.now()
	hash := hashToken(refreshToken)
	sess, err := s.q.GetSessionByRefresh(ctx, store.GetSessionByRefreshParams{RefreshHash: hash, Now: now.UnixMilli()})
	prev := []byte(nil)
	rotatedAt := sql.NullInt64{Int64: now.UnixMilli(), Valid: true}
	switch {
	case err == nil:
		prev = hash
	case errors.Is(err, sql.ErrNoRows):
		sess, err = s.q.GetSessionByPrevRefresh(ctx, store.GetSessionByPrevRefreshParams{PrevRefreshHash: hash, Now: now.UnixMilli()})
		if errors.Is(err, sql.ErrNoRows) {
			return Tokens{}, ErrUnauthorized
		}
		if err != nil {
			return Tokens{}, err
		}
		if !sess.RotatedAt.Valid || now.Sub(time.UnixMilli(sess.RotatedAt.Int64)) > refreshGrace {
			if err := s.q.DeleteSession(ctx, sess.ID); err != nil {
				return Tokens{}, err
			}
			s.log.Warn("refresh token reused; session revoked", "session", sess.ID, "user", sess.UserID, "ip", ip)
			return Tokens{}, ErrUnauthorized
		}
		// 网络重试：重新轮换，但保留最初的轮换时间，宽限期不随重试延长
		prev, rotatedAt = sess.PrevRefreshHash, sess.RotatedAt
	default:
		return Tokens{}, err
	}

	user, err := s.q.GetUserByID(ctx, sess.UserID)
	if err != nil || user.Disabled != 0 {
		return Tokens{}, ErrUnauthorized
	}
	access, accessHash := newToken()
	refresh, refreshHash := newToken()
	t := Tokens{AccessToken: access, AccessExpires: now.Add(androidAccessTTL), RefreshToken: refresh, SessionExpires: now.Add(androidSessionTTL)}
	err = s.q.RotateSession(ctx, store.RotateSessionParams{
		AccessHash: accessHash, AccessExpiresAt: t.AccessExpires.UnixMilli(), RefreshHash: refreshHash,
		PrevRefreshHash: prev, RotatedAt: rotatedAt, ExpiresAt: t.SessionExpires.UnixMilli(),
		LastSeenAt: now.UnixMilli(), Ip: ip.String(), ID: sess.ID,
	})
	if err != nil {
		return Tokens{}, err
	}
	return t, nil
}

// Logout 注销会话。
func (s *Service) Logout(ctx context.Context, p *Principal) error {
	return s.q.DeleteSession(ctx, p.Session.ID)
}

// ResetPassword 修改密码并注销该用户的全部会话（`easyeye reset-password`，docs/04 §4.1）。
func (s *Service) ResetPassword(ctx context.Context, username, password string) error {
	u, err := s.q.GetUserByUsername(ctx, strings.ToLower(strings.TrimSpace(username)))
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("no user named %q", username)
	}
	if err != nil {
		return err
	}
	if err := CheckPassword(password, u.Username); err != nil {
		return err
	}
	hash, err := s.hasher.Hash(ctx, password)
	if err != nil {
		return err
	}
	now := s.now().UnixMilli()
	return s.db.Tx(ctx, func(q *store.Queries) error {
		if err := q.UpdatePassword(ctx, store.UpdatePasswordParams{PasswordHash: hash, PasswordChangedAt: now, UpdatedAt: now, ID: u.ID}); err != nil {
			return err
		}
		return q.DeleteUserSessions(ctx, u.ID)
	})
}

// RunCleanup 定期删除过期会话和限速记录，直到 ctx 结束。
func (s *Service) RunCleanup(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if n, err := s.q.DeleteExpiredSessions(ctx, s.now().UnixMilli()); err != nil {
			if ctx.Err() == nil {
				s.log.Warn("delete expired sessions", "err", err)
			}
		} else if n > 0 {
			s.log.Debug("deleted expired sessions", "count", n)
		}
		s.limiter.prune()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
