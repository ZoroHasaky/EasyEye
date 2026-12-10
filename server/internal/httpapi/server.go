package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"easyeye/internal/version"
	"easyeye/internal/webui"
)

const (
	basePath   = "/api/v1"
	apiVersion = 1
	// 服务器名称在 M1 起保存在 settings 表中，可在初始化向导里修改。
	defaultServerName = "易家看"
)

// Server 实现由 api/openapi.yaml 生成的 StrictServerInterface。
type Server struct{}

func NewServer() *Server { return &Server{} }

func (s *Server) GetSystemInfo(ctx context.Context, _ GetSystemInfoRequestObject) (GetSystemInfoResponseObject, error) {
	return GetSystemInfo200JSONResponse{
		Name:          defaultServerName,
		Version:       version.Version,
		ApiVersion:    apiVersion,
		SetupRequired: true,
	}, nil
}

// NewRouter 组装全部路由：/api/v1 下是接口，其余路径是 Web 前端。
func NewRouter(s *Server) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)

	strict := NewStrictHandlerWithOptions(s, nil, StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			slog.Error("request failed", "path", r.URL.Path, "err", err)
			writeError(w, http.StatusInternalServerError, "internal", "internal server error")
		},
	})
	HandlerWithOptions(strict, ChiServerOptions{
		BaseURL:    basePath,
		BaseRouter: r,
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		},
	})
	r.Handle(basePath+"/*", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "no such endpoint")
	}))
	r.Handle("/*", webui.Handler())
	return r
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(ErrorResponse{Error: ErrorBody{Code: code, Message: message}})
}
