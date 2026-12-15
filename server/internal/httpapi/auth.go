package httpapi

import (
	"context"
	"crypto/subtle"
	"errors"
	"mime"
	"net/http"
	"strings"
	"time"

	"easyeye/internal/apierr"
	"easyeye/internal/auth"
	"easyeye/internal/authz"
	"easyeye/internal/httpx"
)

const (
	sessionCookie = "easyeye_session"
	csrfCookie    = "easyeye_csrf"
	csrfHeader    = "X-CSRF-Token"
)

type access int

const (
	accessPublic   access = iota + 1 // 不需要登录
	accessLoggedIn                   // 任何已登录的用户；涉及单个摄像头的，在 handler 里用 authz.Can 再查
	accessAdmin                      // 只有管理员，成员调用返回 403
)

// operationAccess 登记每个接口的访问规则。没有登记的接口一律拒绝；测试检查它与 api/openapi.yaml 一一对应，
// 并且公开接口正好是 openapi.yaml 中写了 security: [] 的那些（docs/04 §5 路由权限矩阵）。
var operationAccess = map[string]access{
	"GetSystemInfo":  accessPublic,
	"GetSetupStatus": accessPublic,
	"Setup":          accessPublic,
	"Login":          accessPublic,
	"RefreshToken":   accessPublic,
	"CheckInvite":    accessPublic,
	"AcceptInvite":   accessPublic,

	"Logout":          accessLoggedIn,
	"GetMe":           accessLoggedIn,
	"ChangePassword":  accessLoggedIn,
	"ListMySessions":  accessLoggedIn,
	"DeleteMySession": accessLoggedIn,
	"GetSystemStatus": accessLoggedIn,
	"OpenEvents":      accessLoggedIn,
	"ListCameras":     accessLoggedIn,
	"GetCamera":       accessLoggedIn,
	"ListRooms":       accessLoggedIn,
	// 以下接口涉及单个摄像头，handler 中再用 authz.Can 检查 live 或 playback 权限
	"GetCameraSnapshot": accessLoggedIn,
	"GetTimeline":       accessLoggedIn,
	"ListMotionEvents":  accessLoggedIn,
	"GetCalendar":       accessLoggedIn,
	"GetPlayback":       accessLoggedIn,
	"GetVod":            accessLoggedIn,
	"CreateWhepSession": accessLoggedIn,
	"UpdateWhepSession": accessLoggedIn,
	"DeleteWhepSession": accessLoggedIn,
	"GetLiveHls":        accessLoggedIn,

	"CreateCamera":          accessAdmin,
	"UpdateCamera":          accessAdmin,
	"SetMotionMasks":        accessAdmin,
	"ListUsers":             accessAdmin,
	"CreateUser":            accessAdmin,
	"UpdateUser":            accessAdmin,
	"DeleteUser":            accessAdmin,
	"SetUserPermissions":    accessAdmin,
	"ListUserSessions":      accessAdmin,
	"DeleteUserSession":     accessAdmin,
	"ListInvites":           accessAdmin,
	"CreateInvite":          accessAdmin,
	"DeleteInvite":          accessAdmin,
	"DiscoverOnvif":         accessAdmin,
	"ProbeOnvif":            accessAdmin,
	"ListBrands":            accessAdmin,
	"GetStorageSettings":    accessAdmin,
	"UpdateStorageSettings": accessAdmin,
	"DeleteCamera":          accessAdmin,
	"ReorderCameras":        accessAdmin,
	"ProbeCamera":           accessAdmin,
	"CreateRoom":            accessAdmin,
	"UpdateRoom":            accessAdmin,
	"DeleteRoom":            accessAdmin,
	"ReorderRooms":          accessAdmin,
	"ListRecordings":        accessAdmin,
	"DeleteRecordings":      accessAdmin,
	"ClearRecordings":       accessAdmin,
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
	errAdminOnly     = apierr.New(http.StatusForbidden, apierr.CodeForbidden, "administrators only")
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

// userAgent 返回“浏览器 · 系统”形式的设备名称，例如“Edge · Windows”，用于“我的设备”列表。认不出时返回截断的原文。
func userAgent(ctx context.Context) string {
	ua, _ := ctx.Value(userAgentKey).(string)
	return deviceName(ua)
}

func deviceName(ua string) string {
	has := func(s string) bool { return strings.Contains(ua, s) }
	browser := ""
	switch {
	case has("Edg/"):
		browser = "Edge"
	case has("MicroMessenger"):
		browser = "微信"
	case has("Firefox/"):
		browser = "Firefox"
	case has("Chrome/") || has("CriOS/"):
		browser = "Chrome"
	case has("Safari/"):
		browser = "Safari"
	}
	system := ""
	switch {
	case has("iPhone"):
		system = "iPhone"
	case has("iPad"):
		system = "iPad"
	case has("Android"):
		system = "Android"
	case has("Windows"):
		system = "Windows"
	case has("Mac OS X"):
		system = "macOS"
	case has("Linux"):
		system = "Linux"
	}
	switch {
	case browser != "" && system != "":
		return browser + " · " + system
	case browser != "" || system != "":
		return browser + system
	}
	if r := []rune(ua); len(r) > 64 {
		return string(r[:64])
	}
	return ua
}

// authMiddleware 在每个接口执行前检查初始化状态、访问规则、登录状态和 CSRF。
func (s *Server) authMiddleware(f StrictHandlerFunc, operationID string) StrictHandlerFunc {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
		ctx, err := s.checkAccess(ctx, w, r, operationID)
		if err != nil {
			return nil, err
		}
		return f(ctx, w, r, request)
	}
}

// checkAccess 按 operationAccess 检查请求，返回带有请求方的 ctx。生成的接口和手写的媒体接口都用它。
func (s *Server) checkAccess(ctx context.Context, w http.ResponseWriter, r *http.Request, operationID string) (context.Context, error) {
	rule := operationAccess[operationID]
	if rule == 0 {
		return nil, apierr.Internal(errors.New("no access rule for operation " + operationID))
	}
	if !s.auth.Initialized() && !setupOperations[operationID] {
		return nil, errSetupRequired
	}
	ctx = context.WithValue(ctx, userAgentKey, r.UserAgent())
	p, err := s.authenticate(ctx, w, r)
	if err != nil && !errors.Is(err, auth.ErrUnauthorized) {
		return nil, err
	}
	if rule == accessPublic {
		// 登录、注册等公开写接口只接受 JSON：跨站表单只能发 text/plain 等简单类型，
		// 发 JSON 要先经过 CORS 预检（服务端不允许跨源），这样就无法用别人的浏览器登录攻击者的账号（login CSRF）
		if unsafeMethod(r.Method) && r.ContentLength != 0 && !isJSON(r.Header.Get("Content-Type")) {
			return nil, apierr.New(http.StatusUnsupportedMediaType, apierr.CodeBadRequest, "content type must be application/json")
		}
		if p != nil {
			ctx = context.WithValue(ctx, principalKey, p)
		}
		return ctx, nil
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
	if rule == accessAdmin && !authz.IsAdmin(p.User) {
		return nil, errAdminOnly
	}
	return context.WithValue(ctx, principalKey, p), nil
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
	// #nosec G124 -- Path、Secure、SameSite 在循环中统一设置；CSRF Cookie 要给页面脚本读，不能 HttpOnly
	for _, c := range []*http.Cookie{
		{Name: sessionCookie, Value: t.AccessToken, HttpOnly: true},
		{Name: csrfCookie, Value: t.CSRFToken}, // #nosec G124 -- 同上
	} {
		c.Path, c.MaxAge, c.Secure, c.SameSite = "/", maxAge, secure, http.SameSiteLaxMode
		http.SetCookie(w, c)
	}
}

func clearSessionCookies(w http.ResponseWriter, secure bool) {
	for _, name := range []string{sessionCookie, csrfCookie} {
		// #nosec G124 -- 删除 Cookie，属性与写入时一致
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

func isJSON(contentType string) bool {
	mt, _, err := mime.ParseMediaType(contentType)
	return err == nil && mt == "application/json"
}
