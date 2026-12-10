package main

import (
	"context"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"easyeye/internal/media"
)

//go:embed lab.html
var labPage []byte

// servePublic 提供 M0-3 测试页面和媒体代理。访问需要启动时打印的令牌（局域网内的手机也能打开）。
func (l *lab) servePublic(ctx context.Context) {
	proxy := &media.Proxy{
		WebRTCBase: fmt.Sprintf("http://127.0.0.1:%d", l.ports.WebRTC),
		HLSBase:    fmt.Sprintf("http://127.0.0.1:%d", l.ports.HLS),
		Cred:       l.server,
		SessionURL: func(id string) string { return "/api/v1/media/whep/" + id },
	}
	const owner = "lab"
	stream := func(r *http.Request) (string, bool) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil || !l.hasCamera(id) {
			return "", false
		}
		switch r.PathValue("stream") {
		case "main":
			return mainPath(id), true
		case "sub":
			return subPath(id), true
		}
		return "", false
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(labPage)
	})
	mux.HandleFunc("GET /lab/hls.js", func(w http.ResponseWriter, r *http.Request) {
		// 容器中用 LAB_HLSJS 指定；开发时取 web/node_modules 里的版本
		p := os.Getenv("LAB_HLSJS")
		if p == "" {
			p = filepath.Join(filepath.Dir(l.cfg.DataDir), "..", "..", "web", "node_modules", "hls.js", "dist", "hls.min.js")
		}
		http.ServeFile(w, r, p)
	})
	mux.HandleFunc("GET /lab/cameras", l.handleCameras)
	mux.HandleFunc("POST /lab/results", func(w http.ResponseWriter, r *http.Request) {
		body := http.MaxBytesReader(w, r.Body, 1<<20)
		f, err := os.Create(filepath.Join(l.cfg.DataDir, "browser-results.json"))
		if err == nil {
			_, _ = f.ReadFrom(body)
			f.Close()
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /api/v1/media/cameras/{id}/{stream}/whep", func(w http.ResponseWriter, r *http.Request) {
		if p, ok := stream(r); ok {
			proxy.WHEP(w, r, owner, p)
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("PATCH /api/v1/media/whep/{sid}", func(w http.ResponseWriter, r *http.Request) {
		proxy.WHEPSession(w, r, owner, r.PathValue("sid"))
	})
	mux.HandleFunc("DELETE /api/v1/media/whep/{sid}", func(w http.ResponseWriter, r *http.Request) {
		proxy.WHEPSession(w, r, owner, r.PathValue("sid"))
	})
	mux.HandleFunc("GET /api/v1/media/cameras/{id}/{stream}/hls/{rest...}", func(w http.ResponseWriter, r *http.Request) {
		if p, ok := stream(r); ok {
			proxy.HLS(w, r, p, r.PathValue("rest"))
			return
		}
		http.NotFound(w, r)
	})
	l.registerPlayback(mux)

	mux.HandleFunc("POST /lab/client-log", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
		l.log.Info("client", "ip", r.RemoteAddr, "data", string(body))
		w.WriteHeader(http.StatusNoContent)
	})

	srv := &http.Server{Addr: fmt.Sprintf(":%d", l.cfg.HTTPPort), Handler: l.accessLog(l.requireToken(mux)), ReadHeaderTimeout: 10 * time.Second}
	for _, ip := range lanIPs() {
		l.log.Info("test page", "url", fmt.Sprintf("http://%s:%d/?t=%s", ip, l.cfg.HTTPPort, l.labToken))
	}
	_ = os.WriteFile(filepath.Join(l.cfg.DataDir, "lab-url.txt"), []byte(fmt.Sprintf("http://127.0.0.1:%d/?t=%s\n", l.cfg.HTTPPort, l.labToken)), 0o600)
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		l.log.Error("public listener", "err", err)
	}
}

// requireToken：带 ?t=令牌 访问一次后写入 Cookie，之后的请求（包括 hls.js 的分片请求）都靠 Cookie 鉴权。
func (l *lab) requireToken(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if t := r.URL.Query().Get("t"); t != "" && subtle.ConstantTimeCompare([]byte(t), []byte(l.labToken)) == 1 {
			http.SetCookie(w, &http.Cookie{Name: "lab", Value: l.labToken, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode})
			if r.URL.Path == "/" {
				http.Redirect(w, r, "/", http.StatusFound)
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		if c, err := r.Cookie("lab"); err == nil && subtle.ConstantTimeCompare([]byte(c.Value), []byte(l.labToken)) == 1 {
			next.ServeHTTP(w, r)
			return
		}
		http.Error(w, "unauthorized: open the URL with ?t=<token> printed at startup", http.StatusUnauthorized)
	})
}

// accessLog 记录 WHEP 请求和所有失败的接口请求（包括没带访问码被拒绝的），便于排查客户端问题。
// LL-HLS 分片请求很多，成功的不记录。
func (l *lab) accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") && !strings.HasPrefix(r.URL.Path, "/lab/") {
			next.ServeHTTP(w, r)
			return
		}
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		start := time.Now()
		next.ServeHTTP(sw, r)
		if strings.Contains(r.URL.Path, "/whep") || sw.status >= 400 {
			ua := r.UserAgent()
			if len(ua) > 120 {
				ua = ua[:120]
			}
			l.log.Info("http", "method", r.Method, "path", r.URL.Path, "status", sw.status,
				"ms", time.Since(start).Milliseconds(), "ip", r.RemoteAddr, "ua", ua)
		}
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// Flush 让 LL-HLS 的流式转发继续工作。
func (s *statusWriter) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func (l *lab) hasCamera(id int) bool {
	for _, c := range l.cfg.Cameras {
		if c.ID == id {
			return true
		}
	}
	return false
}

// handleCameras 返回摄像头列表和各路径的编码信息（来自 MediaMTX 控制 API）。
func (l *lab) handleCameras(w http.ResponseWriter, r *http.Request) {
	items, _ := l.paths(r.Context())
	tracks := map[string]any{}
	for _, it := range items {
		if n, ok := it["name"].(string); ok {
			tracks[n] = map[string]any{"ready": it["ready"], "tracks": it["tracks"]}
		}
	}
	type cam struct {
		ID   int            `json:"id"`
		Name string         `json:"name"`
		Main map[string]any `json:"main"`
		Sub  map[string]any `json:"sub,omitempty"`
	}
	var out []cam
	for _, c := range l.cfg.Cameras {
		e := cam{ID: c.ID, Name: c.Name}
		e.Main, _ = tracks[mainPath(c.ID)].(map[string]any)
		if c.Sub != "" {
			e.Sub, _ = tracks[subPath(c.ID)].(map[string]any)
		}
		out = append(out, e)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

func lanIPs() []string {
	ips := []string{"127.0.0.1"}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
			ips = append(ips, n.IP.String())
		}
	}
	return ips
}
