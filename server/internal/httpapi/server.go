package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"time"

	"github.com/go-chi/chi/v5"

	"easyeye/internal/apierr"
	"easyeye/internal/db"
	"easyeye/internal/httpx"
	"easyeye/internal/version"
	"easyeye/internal/webui"
)

const (
	basePath   = "/api/v1"
	apiVersion = 1
	// maxBodyBytes 是接口请求体的上限。目前没有需要上传文件的接口。
	maxBodyBytes = 1 << 20

	// settingServerName 是服务器名称，在初始化向导里设置（docs/03 §10）。
	settingServerName = "server.name"
	defaultServerName = "易家看"
)

// Server 实现由 api/openapi.yaml 生成的 StrictServerInterface。
type Server struct {
	db  *db.DB
	log *slog.Logger
}

func NewServer(d *db.DB, log *slog.Logger) *Server {
	return &Server{db: d, log: log}
}

func (s *Server) GetSystemInfo(ctx context.Context, _ GetSystemInfoRequestObject) (GetSystemInfoResponseObject, error) {
	name := defaultServerName
	if err := s.db.GetSetting(ctx, settingServerName, &name); err != nil && !errors.Is(err, db.ErrNotFound) {
		return nil, err
	}
	return GetSystemInfo200JSONResponse{
		Name:          name,
		Version:       version.Version,
		ApiVersion:    apiVersion,
		SetupRequired: true,
	}, nil
}

// healthz 供 `easyeye healthcheck`（Docker HEALTHCHECK）调用，不在 /api/v1 下（docs/03 §11.3）。
// 只返回状态，原因写日志，避免经反向代理暴露内部信息。
func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := s.db.CheckWritable(ctx); err != nil {
		s.log.Warn("health check failed", "check", "database", "err", err)
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("unhealthy\n"))
		return
	}
	_, _ = w.Write([]byte("ok\n"))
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

	r.Route(basePath, func(api chi.Router) {
		api.Use(httpx.LimitBody(maxBodyBytes), noStore)
		api.NotFound(notFound)
		api.MethodNotAllowed(methodNotAllowed)
		strict := NewStrictHandlerWithOptions(s, nil, StrictHTTPServerOptions{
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
