package media

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"easyeye/internal/mtx"
)

// fakeMTX 模拟 MediaMTX 的 WHEP 和 HLS 接口，并检查内部凭据。
func fakeMTX(t *testing.T, cred mtx.Credential) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != cred.User || p != cred.Pass {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/cam_1_main/whep":
			body, _ := io.ReadAll(r.Body)
			if !strings.HasPrefix(string(body), "v=0") {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.Header().Set("Location", "/cam_1_main/whep/abc-123")
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, "v=0 answer")
		case r.URL.Path == "/cam_1_main/whep/abc-123" && (r.Method == http.MethodPatch || r.Method == http.MethodDelete):
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/cam_9_main/whep":
			w.WriteHeader(http.StatusNotFound)
		case r.Method == http.MethodGet && r.URL.Path == "/cam_1_main/index.m3u8" && r.URL.RawQuery == "":
			// MediaMTX 1.22 第一次请求会重定向做 Cookie 检测
			w.Header().Set("Location", "/cam_1_main/index.m3u8?cookieCheck=1")
			w.WriteHeader(http.StatusFound)
		case r.Method == http.MethodGet && r.URL.Path == "/cam_1_main/index.m3u8":
			if r.Header.Get("Cookie") != "" {
				t.Error("client cookie leaked to MediaMTX")
			}
			w.Header().Set("Set-Cookie", "mtx=1")
			_, _ = io.WriteString(w, "#EXTM3U")
		case r.Method == http.MethodGet && r.URL.Path == "/cam_1_main/video1_stream.m3u8":
			// 会话已过期
			w.WriteHeader(http.StatusUnauthorized)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func newProxy(t *testing.T) (*Proxy, *httptest.Server) {
	cred := mtx.Credential{User: "srv", Pass: "secret"}
	srv := fakeMTX(t, cred)
	return &Proxy{
		WebRTCBase: srv.URL, HLSBase: srv.URL, Cred: cred,
		SessionURL: func(id string) string { return "/api/v1/media/whep/" + id },
	}, srv
}

func TestWHEPFlow(t *testing.T) {
	p, srv := newProxy(t)
	defer srv.Close()

	rec := httptest.NewRecorder()
	p.WHEP(rec, httptest.NewRequest(http.MethodPost, "/x", strings.NewReader("v=0 offer")), "alice", "cam_1_main")
	if rec.Code != http.StatusCreated || rec.Body.String() != "v=0 answer" {
		t.Fatalf("offer: %d %q", rec.Code, rec.Body)
	}
	loc := rec.Header().Get("Location")
	if !strings.HasPrefix(loc, "/api/v1/media/whep/") || strings.Contains(loc, "abc-123") {
		t.Fatalf("location not rewritten: %q", loc)
	}
	id := strings.TrimPrefix(loc, "/api/v1/media/whep/")

	rec = httptest.NewRecorder()
	p.WHEPSession(rec, httptest.NewRequest(http.MethodPatch, "/x", strings.NewReader("a=candidate")), "mallory", id)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("other user could patch session: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	p.WHEPSession(rec, httptest.NewRequest(http.MethodDelete, "/x", nil), "alice", id)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	p.WHEPSession(rec, httptest.NewRequest(http.MethodDelete, "/x", nil), "alice", id)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("double delete: %d", rec.Code)
	}
}

func TestWHEPOfflineCamera(t *testing.T) {
	p, srv := newProxy(t)
	defer srv.Close()
	rec := httptest.NewRecorder()
	p.WHEP(rec, httptest.NewRequest(http.MethodPost, "/x", strings.NewReader("v=0")), "alice", "cam_9_main")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestHLSProxy(t *testing.T) {
	p, srv := newProxy(t)
	defer srv.Close()
	rec := httptest.NewRecorder()
	p.HLS(rec, httptest.NewRequest(http.MethodGet, "/api/v1/media/cameras/1/main/hls/index.m3u8", nil), "cam_1_main", "index.m3u8")
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/api/v1/media/cameras/1/main/hls/index.m3u8?cookieCheck=1" {
		t.Fatalf("redirect not rewritten: %d %q", rec.Code, rec.Header().Get("Location"))
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/media/cameras/1/main/hls/index.m3u8?cookieCheck=1", nil)
	req.Header.Set("Cookie", "session=user-secret")
	rec = httptest.NewRecorder()
	p.HLS(rec, req, "cam_1_main", "index.m3u8")
	if rec.Code != http.StatusOK || rec.Body.String() != "#EXTM3U" {
		t.Fatalf("hls: %d %q", rec.Code, rec.Body)
	}
	if rec.Header().Get("Set-Cookie") != "" {
		t.Fatal("MediaMTX cookie forwarded to client")
	}
	rec = httptest.NewRecorder()
	p.HLS(rec, httptest.NewRequest(http.MethodGet, "/x", nil), "cam_1_main", "video1_stream.m3u8")
	if rec.Code != http.StatusNotFound {
		t.Errorf("expired session: status %d, want 404", rec.Code)
	}
	for _, bad := range []string{"../secret", "a/../../b", "x y"} {
		rec = httptest.NewRecorder()
		p.HLS(rec, httptest.NewRequest(http.MethodGet, "/x", nil), "cam_1_main", bad)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%q: status %d", bad, rec.Code)
		}
	}
}
