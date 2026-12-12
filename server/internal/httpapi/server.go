package httpapi

import (
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"easyeye/internal/apierr"
	"easyeye/internal/auth"
	"easyeye/internal/authz"
	"easyeye/internal/camera"
	"easyeye/internal/db"
	"easyeye/internal/db/store"
	"easyeye/internal/engine"
	"easyeye/internal/httpx"
	"easyeye/internal/identity"
	"easyeye/internal/media"
	"easyeye/internal/playback"
	"easyeye/internal/sysinfo"
	"easyeye/internal/version"
	"easyeye/internal/webui"
)

// APIVersion 是 API 大版本号，对应路径前缀 /api/v1。/system/info 和 mDNS 的 TXT 记录中返回。
const APIVersion = 1

const (
	basePath = "/api/v1"
	// maxBodyBytes 是接口请求体的上限。目前没有需要上传文件的接口。
	maxBodyBytes = 1 << 20

	// settingExternalHosts 是“外网访问设置”中填写的地址（docs/05 §2.5），用于判断请求是否来自外网。
	settingExternalHosts = "network.external_hosts"
)

// MediaEngine 是媒体引擎（*engine.Engine）提供给接口的部分。测试中不启动媒体引擎时为 nil。
type MediaEngine interface {
	CameraStatus(id int64) (engine.Status, bool)
	Healthy(ctx context.Context) error
	StreamPath(id int64, stream string) (string, bool)
	Proxy() *media.Proxy
	Snapshot(ctx context.Context, id int64, fresh bool) ([]byte, error)
}

type Deps struct {
	DB       *db.DB
	Auth     *auth.Service
	Cameras  *camera.Service
	Engine   MediaEngine
	Identity *identity.Identity
	Log      *slog.Logger
	// RecordingsDir 在初始化向导中显示，并读取所在卷的空间；回放从这里读录像
	RecordingsDir string
	// LiveRecordings 提供正在写入的录像的切分点（*recording.Indexer），可以为空
	LiveRecordings playback.LiveSource
	// Storage 是存储管理（*recording.Storage），可以为空
	Storage StorageManager
	// DefaultTimezone 是初始化向导中预填的家庭时区，取容器的 TZ
	DefaultTimezone string
	// APKPath 是镜像内置的 Android App，由 /download/android 提供；文件不存在时不提供
	APKPath string
}

// Server 实现由 api/openapi.yaml 生成的 StrictServerInterface。
type Server struct {
	db              *db.DB
	auth            *auth.Service
	cameras         *camera.Service
	engine          MediaEngine
	identity        *identity.Identity
	log             *slog.Logger
	recordingsDir   string
	liveRecordings  playback.LiveSource
	storage         StorageManager
	cpu             cpuSampler
	hub             *hub
	authz           *authz.Checker
	defaultTimezone string
	local           sysinfo.LocalPrefixes
	apkPath         string
}

func NewServer(d Deps) *Server {
	tz := d.DefaultTimezone
	if _, err := time.LoadLocation(tz); err != nil || tz == "" || tz == "Local" {
		tz = "Asia/Shanghai"
	}
	s := &Server{db: d.DB, auth: d.Auth, cameras: d.Cameras, engine: d.Engine, identity: d.Identity, log: d.Log,
		recordingsDir: d.RecordingsDir, liveRecordings: d.LiveRecordings, storage: d.Storage, defaultTimezone: tz, apkPath: d.APKPath}
	s.hub = &hub{s: s, conns: map[*wsConn]struct{}{}}
	s.authz = authz.NewChecker(d.DB.Queries(), d.Log)
	d.Auth.SetOnUsersChanged(s.onUsersChanged)
	// 启动时就开始采样 CPU，打开系统状态页时直接有数值，不用等一个采样周期
	s.cpu.start()
	return s
}

func (s *Server) GetSystemInfo(ctx context.Context, req GetSystemInfoRequestObject) (GetSystemInfoResponseObject, error) {
	name := auth.DefaultServerName
	if err := s.db.GetSetting(ctx, auth.SettingServerName, &name); err != nil && !errors.Is(err, db.ErrNotFound) {
		return nil, err
	}
	id, err := uuid.Parse(s.identity.ID)
	if err != nil {
		return nil, err
	}
	info := GetSystemInfo200JSONResponse{
		Name:          name,
		Version:       version.Version,
		ApiVersion:    APIVersion,
		SetupRequired: !s.auth.Initialized(),
		ServerId:      id,
		PublicKey:     s.identity.PublicKeyBase64(),
		Fingerprint:   s.identity.Fingerprint,
		Connection:    s.connection(ctx),
		MinAppVersion: ptr(MinAppVersion),
	}
	// 内置的 APK 与服务器一起构建，版本号相同（docs/07 §1）
	if s.apkAvailable() {
		info.AppVersion = ptr(version.Version)
	}
	if req.Params.Nonce != nil {
		sig, err := s.identity.SignNonce(*req.Params.Nonce)
		if errors.Is(err, identity.ErrBadNonce) {
			return nil, apierr.BadRequest(err.Error()).WithDetails(map[string]any{"field": "nonce"})
		}
		if err != nil {
			return nil, err
		}
		b64 := base64.StdEncoding.EncodeToString(sig)
		info.Signature = &b64
	}
	return info, nil
}

// connection 判断请求是否来自外网、是否经 HTTPS 到达（docs/04 §6.2）。满足任一条件即算外网：
//   - Host 是“外网访问设置”中填写的地址（经 frp 等转发时来源 IP 是内网地址，只能靠这一条）；
//   - 来源 IP 是公网地址，并且不在服务器网卡的网段内（家里的公网 IPv6 设备与服务器同一前缀）。
func (s *Server) connection(ctx context.Context) ConnectionInfo {
	c := ConnectionInfo{Secure: httpx.IsSecure(ctx)}
	if ip := httpx.ClientIP(ctx); sysinfo.IsPublic(ip) {
		c.External = true
		for _, p := range s.local.Get() {
			if p.Contains(ip) {
				c.External = false
				break
			}
		}
	}
	var hosts []string
	if err := s.db.GetSetting(ctx, settingExternalHosts, &hosts); err == nil {
		reqHost := hostOnly(requestHost(ctx))
		for _, h := range hosts {
			if reqHost != "" && strings.EqualFold(hostOnly(h), reqHost) {
				c.External = true
			}
		}
	}
	return c
}

func hostOnly(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return strings.Trim(h, "[]")
	}
	return strings.Trim(hostport, "[]")
}

func (s *Server) GetSetupStatus(ctx context.Context, _ GetSetupStatusRequestObject) (GetSetupStatusResponseObject, error) {
	if s.auth.Initialized() {
		return GetSetupStatus200JSONResponse{SetupRequired: false}, nil
	}
	locked := s.auth.SetupLocked()
	st := GetSetupStatus200JSONResponse{
		SetupRequired:   true,
		CodeLocked:      &locked,
		RecordingsDir:   &s.recordingsDir,
		DefaultTimezone: &s.defaultTimezone,
	}
	if total, free, err := sysinfo.DiskSpace(s.recordingsDir); err == nil {
		st.Storage = &StorageSpace{TotalBytes: int64(total), FreeBytes: int64(free)} //nolint:gosec // 磁盘容量不会超过 int64
	} else {
		s.log.Warn("read recordings disk space", "dir", s.recordingsDir, "err", err)
	}
	return st, nil
}

func (s *Server) Setup(ctx context.Context, req SetupRequestObject) (SetupResponseObject, error) {
	b := req.Body
	err := s.auth.Setup(ctx, auth.SetupRequest{
		Code: b.SetupCode, Username: b.Username, DisplayName: deref(b.DisplayName), Password: b.Password,
		ServerName: deref(b.ServerName), Timezone: b.Timezone,
	})
	if err != nil {
		return nil, err
	}
	return Setup204Response{}, nil
}

func (s *Server) Login(ctx context.Context, req LoginRequestObject) (LoginResponseObject, error) {
	b := req.Body
	device := deref(b.DeviceName)
	if device == "" {
		device = userAgent(ctx)
	}
	res, err := s.auth.Login(ctx, auth.LoginRequest{
		Username: b.Username, Password: b.Password, Client: string(b.Client), DeviceName: device,
		Remember: deref(b.RememberMe), IP: httpx.ClientIP(ctx),
	})
	if err != nil {
		return nil, err
	}
	body := LoginResponse{User: toUser(res.User)}
	if b.Client == LoginRequestClientWeb {
		return loginWebResponse{body: body, tokens: res.Tokens, secure: httpx.IsSecure(ctx)}, nil
	}
	body.Tokens = toTokenPair(res.Tokens)
	return Login200JSONResponse(body), nil
}

func (s *Server) RefreshToken(ctx context.Context, req RefreshTokenRequestObject) (RefreshTokenResponseObject, error) {
	t, err := s.auth.Refresh(ctx, req.Body.RefreshToken, httpx.ClientIP(ctx))
	if err != nil {
		return nil, err
	}
	return RefreshToken200JSONResponse(*toTokenPair(t)), nil
}

func (s *Server) Logout(ctx context.Context, _ LogoutRequestObject) (LogoutResponseObject, error) {
	p := principal(ctx)
	if err := s.auth.Logout(ctx, p); err != nil {
		return nil, err
	}
	s.closeMediaSessions(p)
	s.hub.revokeSession(p.Session.ID)
	if p.ViaCookie {
		return logoutWebResponse{secure: httpx.IsSecure(ctx)}, nil
	}
	return Logout204Response{}, nil
}

func (s *Server) GetMe(ctx context.Context, _ GetMeRequestObject) (GetMeResponseObject, error) {
	return GetMe200JSONResponse(toUser(principal(ctx).User)), nil
}

func toUser(u store.User) User {
	return User{Id: u.ID, Username: u.Username, DisplayName: u.DisplayName, Role: UserRole(u.Role)}
}

func toTokenPair(t auth.Tokens) *TokenPair {
	return &TokenPair{AccessToken: t.AccessToken, AccessTokenExpiresAt: t.AccessExpires.UTC(),
		RefreshToken: t.RefreshToken, SessionExpiresAt: t.SessionExpires.UTC()}
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

// healthz 供 `easyeye healthcheck`（Docker HEALTHCHECK）调用，不在 /api/v1 下（docs/03 §11.3）。
// 只返回状态，原因写日志，避免经反向代理暴露内部信息。
func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	check, err := "database", s.db.CheckWritable(ctx)
	if err == nil && s.engine != nil {
		check, err = "mediamtx", s.engine.Healthy(ctx)
	}
	if err != nil {
		s.log.Warn("health check failed", "check", check, "err", err)
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("unhealthy\n"))
		return
	}
	_, _ = w.Write([]byte("ok\n"))
}

func requestHost(ctx context.Context) string {
	h, _ := ctx.Value(hostKey).(string)
	return h
}

// NewRouter 组装全部路由：/api/v1 下是接口，/healthz 是健康检查，其余路径是 Web 前端。
func NewRouter(s *Server, trustedProxies []netip.Prefix) http.Handler {
	writeErr := func(w http.ResponseWriter, r *http.Request, err error) { httpx.WriteError(w, r, s.log, err) }
	notFound := func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, r, apierr.NotFound("no such endpoint"))
	}
	methodNotAllowed := func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, r, apierr.New(http.StatusMethodNotAllowed, apierr.CodeMethodNotAllowed, "method not allowed"))
	}

	r := chi.NewRouter()
	r.Use(httpx.RealIP(trustedProxies), httpx.AccessLog(s.log), httpx.Recover(s.log), httpx.SecurityHeaders)
	r.MethodNotAllowed(methodNotAllowed)
	r.Get("/healthz", s.healthz)
	r.Get("/download/android", s.downloadAndroid)

	r.Route(basePath, func(api chi.Router) {
		api.Use(httpx.LimitBody(maxBodyBytes), noStore, withHost)
		api.NotFound(notFound)
		api.MethodNotAllowed(methodNotAllowed)
		strict := NewStrictHandlerWithOptions(s, []StrictMiddlewareFunc{s.authMiddleware}, StrictHTTPServerOptions{
			// 请求体解析失败：超过大小限制时是 413，其余是 400
			RequestErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
				if e := apierr.From(err); e.Code == apierr.CodePayloadTooLarge {
					writeErr(w, r, e)
					return
				}
				writeErr(w, r, apierr.BadRequest(err.Error()))
			},
			ResponseErrorHandlerFunc: writeErr,
		})
		s.mediaRoutes(api, writeErr)
		HandlerWithOptions(strict, ChiServerOptions{
			BaseRouter: api,
			// 路径参数、查询参数格式不对
			ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
				writeErr(w, r, apierr.BadRequest(err.Error()))
			},
		})
	})
	r.Handle("/*", webui.Handler())
	return r
}

// noStore 禁止缓存接口响应。媒体分片等可缓存的内容在各自的 handler 中覆盖。
func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// withHost 把请求的 Host 放进 context，供判断外网访问使用（strict handler 拿不到 *http.Request）。
func withHost(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), hostKey, r.Host)))
	})
}
