package httpapi

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"
	"time"

	"easyeye/internal/apierr"
	"easyeye/internal/auth"
	"easyeye/internal/httpx"
)

const (
	sessionCookie = "easyeye_session"
	csrfCookie    = "easyeye_csrf"
	csrfHeader    = "X-CSRF-Token"
)

// 不需要登录的接口，其余接口一律要求登录（默认拒绝）。与 api/openapi.yaml 中 security: [] 的接口一致，由测试检查。
var publicOperations = map[string]bool{
	"GetSystemInfo":  true,
	"GetSetupStatus": true,
	"Setup":          true,
	"Login":          true,
	"RefreshToken":   true,
}

// 尚未初始化时可以调用的接口（docs/04 §3）。
var setupOperations = map[string]bool{
	"GetSystemInfo":  true,
	"GetSetupStatus": true,
	"Setup":          true,
}

var (
	errSetupRequired = apierr.New(http.StatusServiceUnavailable, apierr.CodeSetupRequired, "server is not set up yet")
	errCSRF          = apierr.New(http.StatusForbidden, "csrf_failed", "missing or invalid X-CSRF-Token header")
)

type ctxKey int

const (
	principalKey ctxKey = iota
	userAgentKey
	hostKey
)

// principal 返回已登录的请求方。只有要求登录的接口才保证不为 nil。
func principal(ctx context.Context) *auth.Principal {
	p, _ := ctx.Value(principalKey).(*auth.Principal)
	return p
}

func userAgent(ctx context.Context) string {
	ua, _ := ctx.Value(userAgentKey).(string)
	return ua
}

// authMiddleware 在每个接口执行前检查初始化状态、登录状态和 CSRF。
func (s *Server) authMiddleware(f StrictHandlerFunc, operationID string) StrictHandlerFunc {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
		if !s.auth.Initialized() && !setupOperations[operationID] {
			return nil, errSetupRequired
		}
		ctx = context.WithValue(ctx, userAgentKey, r.UserAgent())
		p, err := s.authenticate(ctx, w, r)
		if err != nil && !errors.Is(err, auth.ErrUnauthorized) {
			return nil, err
		}
		if publicOperations[operationID] {
			if p != nil {
				ctx = context.WithValue(ctx, principalKey, p)
			}
			return f(ctx, w, r, request)
		}
		if p == nil {
			return nil, auth.ErrUnauthorized
		}
		if p.ViaCookie && unsafeMethod(r.Method) {
			got := r.Header.Get(csrfHeader)
			if got == "" || subtle.ConstantTimeCompare([]byte(got), []byte(p.CSRFToken)) != 1 {
				return nil, errCSRF
			}
		}
		return f(context.WithValue(ctx, principalKey, p), w, r, request)
	}
}

func unsafeMethod(m string) bool {
	return m != http.MethodGet && m != http.MethodHead && m != http.MethodOptions
}

// authenticate 从 Authorization 头（Android）或 Cookie（Web）中取令牌并校验。
// 没有令牌或令牌无效时返回 auth.ErrUnauthorized；Cookie 中的令牌无效时顺便清除 Cookie。
func (s *Server) authenticate(ctx context.Context, w http.ResponseWriter, r *http.Request) (*auth.Principal, error) {
	ip := httpx.ClientIP(ctx)
	if h := r.Header.Get("Authorization"); h != "" {
		token, ok := strings.CutPrefix(h, "Bearer ")
		if !ok {
			return nil, auth.ErrUnauthorized
		}
		return s.auth.Authenticate(ctx, strings.TrimSpace(token), false, ip)
	}
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return nil, auth.ErrUnauthorized
	}
	p, err := s.auth.Authenticate(ctx, c.Value, true, ip)
	if errors.Is(err, auth.ErrUnauthorized) {
		clearSessionCookies(w, httpx.IsSecure(ctx))
	}
	if err != nil {
		return nil, err
	}
	if p.Renewed != nil {
		setSessionCookies(w, *p.Renewed, httpx.IsSecure(ctx))
	}
	return p, nil
}

// setSessionCookies 写入会话 Cookie（HttpOnly）和 CSRF Cookie（页面脚本要读，不能 HttpOnly）。
// SameSite=Lax 而不是 Strict：家人从微信等应用点开链接时 Strict Cookie 不会发送（docs/04 §4.3）。
func setSessionCookies(w http.ResponseWriter, t auth.Tokens, secure bool) {
	maxAge := int(time.Until(t.SessionExpires).Seconds())
	for _, c := range []*http.Cookie{
		{Name: sessionCookie, Value: t.AccessToken, HttpOnly: true},
		{Name: csrfCookie, Value: t.CSRFToken},
	} {
		c.Path, c.MaxAge, c.Secure, c.SameSite = "/", maxAge, secure, http.SameSiteLaxMode
		http.SetCookie(w, c)
	}
}

func clearSessionCookies(w http.ResponseWriter, secure bool) {
	for _, name := range []string{sessionCookie, csrfCookie} {
		http.SetCookie(w, &http.Cookie{Name: name, Path: "/", MaxAge: -1, Secure: secure, HttpOnly: name == sessionCookie, SameSite: http.SameSiteLaxMode})
	}
}

// loginWebResponse 在 JSON 响应之外写入 Cookie。生成的响应类型只能设置单个头，写不了两个 Set-Cookie。
type loginWebResponse struct {
	body   LoginResponse
	tokens auth.Tokens
	secure bool
}

func (r loginWebResponse) VisitLoginResponse(w http.ResponseWriter) error {
	setSessionCookies(w, r.tokens, r.secure)
	return Login200JSONResponse(r.body).VisitLoginResponse(w)
}

type logoutWebResponse struct{ secure bool }

func (r logoutWebResponse) VisitLogoutResponse(w http.ResponseWriter) error {
	clearSessionCookies(w, r.secure)
	return Logout204Response{}.VisitLogoutResponse(w)
}
