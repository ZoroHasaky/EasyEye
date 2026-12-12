package httpapi

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"easyeye/internal/engine"
	"easyeye/internal/media"
)

// fakeEngine 用假的 MediaMTX（httptest）代替真实引擎。摄像头 1 在线，有子码流。
type fakeEngine struct {
	proxy   *media.Proxy
	mu      sync.Mutex
	deleted []string // MediaMTX 收到的 DELETE
	fresh   []bool
}

func newFakeEngine(t *testing.T) *fakeEngine {
	e := &fakeEngine{}
	mtx := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/cam_1_sub/whep":
			w.Header().Set("Location", "/cam_1_sub/whep/s1")
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, "v=0 answer")
		case r.URL.Path == "/cam_1_sub/whep/s1" && r.Method == http.MethodPatch:
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/cam_1_sub/whep/s1" && r.Method == http.MethodDelete:
			e.mu.Lock()
			e.deleted = append(e.deleted, r.URL.Path)
			e.mu.Unlock()
		case r.URL.Path == "/cam_1_main/index.m3u8":
			w.Header().Set("Set-Cookie", "mtx=1")
			_, _ = io.WriteString(w, "#EXTM3U")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(mtx.Close)
	e.proxy = &media.Proxy{WebRTCBase: mtx.URL, HLSBase: mtx.URL, SessionURL: func(id string) string { return "/api/v1/media/whep/" + id }}
	return e
}

func (e *fakeEngine) CameraStatus(int64) (engine.Status, bool) { return engine.Status{}, false }
func (e *fakeEngine) Healthy(context.Context) error            { return nil }
func (e *fakeEngine) Proxy() *media.Proxy                      { return e.proxy }

func (e *fakeEngine) StreamPath(id int64, stream string) (string, bool) {
	if id != 1 {
		return "", false
	}
	if stream == "main" {
		return engine.MainPath(id), true
	}
	return engine.SubPath(id), true
}

func (e *fakeEngine) Snapshot(_ context.Context, id int64, fresh bool) ([]byte, error) {
	e.mu.Lock()
	e.fresh = append(e.fresh, fresh)
	e.mu.Unlock()
	if id != 1 {
		return nil, engine.ErrStreamUnavailable
	}
	return []byte("\xff\xd8jpeg"), nil
}

func newMediaTestServer(t *testing.T) (*testServer, *fakeEngine) {
	ts := newTestServer(t)
	e := newFakeEngine(t)
	ts.s.engine = e
	ts.h = NewRouter(ts.s, nil)
	ts.setup(t)
	admin := ts.bearer(t, "admin")
	for _, name := range []string{"门口", "客厅"} {
		if rec := ts.do(t, req{method: http.MethodPost, path: "/api/v1/cameras", header: admin,
			body: CameraInput{Name: ptr(name), MainUrl: ptr("rtsp://192.168.1.64/stream1")}}); rec.Code != http.StatusCreated {
			t.Fatalf("create camera: %d %s", rec.Code, rec.Body)
		}
	}
	return ts, e
}

// sdp 发送非 JSON 请求体。
func (ts *testServer) sdp(t *testing.T, method, path, body string, header map[string]string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	hr := httptest.NewRequest(method, path, strings.NewReader(body))
	hr.Header.Set("Content-Type", "application/sdp")
	for k, v := range header {
		hr.Header.Set(k, v)
	}
	for _, c := range cookies {
		hr.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	ts.h.ServeHTTP(rec, hr)
	return rec
}

func TestWHEPViaCookie(t *testing.T) {
	ts, e := newMediaTestServer(t)
	login := ts.do(t, req{method: http.MethodPost, path: "/api/v1/auth/login",
		body: LoginRequest{Username: "admin", Password: password, Client: LoginRequestClientWeb}})
	sess, csrf := cookie(login, sessionCookie), cookie(login, csrfCookie)
	if sess == nil || csrf == nil {
		t.Fatalf("login: %d %s", login.Code, login.Body)
	}

	// 没有 CSRF 头
	if rec := ts.sdp(t, http.MethodPost, "/api/v1/media/cameras/1/sub/whep", "v=0", nil, sess); rec.Code != http.StatusForbidden || errorCode(t, rec) != "csrf_failed" {
		t.Fatalf("no csrf: %d %s", rec.Code, rec.Body)
	}
	h := map[string]string{csrfHeader: csrf.Value}
	rec := ts.sdp(t, http.MethodPost, "/api/v1/media/cameras/1/sub/whep", "v=0", h, sess)
	if rec.Code != http.StatusCreated || rec.Body.String() != "v=0 answer" {
		t.Fatalf("whep: %d %s", rec.Code, rec.Body)
	}
	loc := rec.Header().Get("Location")
	if !strings.HasPrefix(loc, "/api/v1/media/whep/") || strings.Contains(loc, "s1") {
		t.Fatalf("location %q", loc)
	}
	if rec := ts.sdp(t, http.MethodPatch, loc, "a=candidate", h, sess); rec.Code != http.StatusNoContent {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body)
	}
	// 其他会话（同一用户的另一台设备）不能操作这个会话
	if rec := ts.sdp(t, http.MethodPatch, loc, "a=candidate", ts.bearer(t, "admin")); rec.Code != http.StatusNotFound {
		t.Fatalf("other session patch: %d %s", rec.Code, rec.Body)
	}

	// 注销时关闭该会话的预览
	if rec := ts.sdp(t, http.MethodPost, "/api/v1/auth/logout", "", h, sess); rec.Code != http.StatusNoContent {
		t.Fatalf("logout: %d %s", rec.Code, rec.Body)
	}
	e.mu.Lock()
	deleted := len(e.deleted)
	e.mu.Unlock()
	if deleted != 1 {
		t.Fatalf("MediaMTX got %d DELETEs after logout, want 1", deleted)
	}
}

func TestMediaErrors(t *testing.T) {
	ts, _ := newMediaTestServer(t)
	admin := ts.bearer(t, "admin")
	cases := []struct {
		method, path string
		status       int
		code         string
	}{
		{http.MethodPost, "/api/v1/media/cameras/2/main/whep", http.StatusNotFound, "camera_offline"}, // 引擎中没有这个路径
		{http.MethodPost, "/api/v1/media/cameras/1/main/whep", http.StatusNotFound, "camera_offline"}, // MediaMTX 返回 404
		{http.MethodPost, "/api/v1/media/cameras/9/main/whep", http.StatusNotFound, "not_found"},
		{http.MethodPost, "/api/v1/media/cameras/1/hd/whep", http.StatusBadRequest, "bad_request"},
		{http.MethodPost, "/api/v1/media/cameras/x/main/whep", http.StatusBadRequest, "bad_request"},
		{http.MethodDelete, "/api/v1/media/whep/nope", http.StatusNotFound, "not_found"},
		{http.MethodGet, "/api/v1/media/cameras/1/sub/hls/index.m3u8", http.StatusNotFound, "camera_offline"},
		{http.MethodGet, "/api/v1/media/cameras/1/main/hls/../x", http.StatusBadRequest, "bad_request"},
	}
	for _, c := range cases {
		rec := ts.sdp(t, c.method, c.path, "v=0", admin)
		if rec.Code != c.status || errorCode(t, rec) != c.code {
			t.Errorf("%s %s: %d %s, want %d %s", c.method, c.path, rec.Code, rec.Body, c.status, c.code)
		}
	}
}

func TestLiveHLS(t *testing.T) {
	ts, _ := newMediaTestServer(t)
	rec := ts.sdp(t, http.MethodGet, "/api/v1/media/cameras/1/main/hls/index.m3u8", "", ts.bearer(t, "admin"))
	if rec.Code != http.StatusOK || rec.Body.String() != "#EXTM3U" {
		t.Fatalf("hls: %d %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("Set-Cookie") != "" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("headers: %v", rec.Header())
	}
}

func TestSnapshot(t *testing.T) {
	ts, e := newMediaTestServer(t)
	admin := ts.bearer(t, "admin")
	rec := ts.do(t, req{method: http.MethodGet, path: "/api/v1/cameras/1/snapshot?fresh=true", header: admin})
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/jpeg" || !strings.HasPrefix(rec.Body.String(), "\xff\xd8") {
		t.Fatalf("snapshot: %d %v", rec.Code, rec.Header())
	}
	if rec := ts.do(t, req{method: http.MethodGet, path: "/api/v1/cameras/2/snapshot", header: admin}); rec.Code != http.StatusNotFound || errorCode(t, rec) != "camera_offline" {
		t.Fatalf("offline snapshot: %d %s", rec.Code, rec.Body)
	}
	if rec := ts.do(t, req{method: http.MethodGet, path: "/api/v1/cameras/9/snapshot", header: admin}); rec.Code != http.StatusNotFound || errorCode(t, rec) != "not_found" {
		t.Fatalf("missing camera: %d %s", rec.Code, rec.Body)
	}
	if len(e.fresh) != 2 || !e.fresh[0] || e.fresh[1] {
		t.Errorf("fresh flags %v", e.fresh)
	}
}

// 撤销成员的预览权限后，已经建立的 WebRTC 预览也要断开：媒体流不再经过鉴权（docs/04 §5）。
func TestRevokeLiveClosesPreview(t *testing.T) {
	ts, e := newMediaTestServer(t)
	admin := ts.bearer(t, "admin")
	rec := ts.do(t, req{method: http.MethodPost, path: "/api/v1/users", header: admin, body: UserCreate{
		Username: "kid", Password: password, Permissions: &[]CameraPermission{{CameraId: 1, Live: true}, {CameraId: 2, Live: true}},
	}})
	m := decode[Member](t, rec)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create member: %d %s", rec.Code, rec.Body)
	}
	kid := ts.bearer(t, "kid")
	if rec := ts.sdp(t, http.MethodPost, "/api/v1/media/cameras/1/sub/whep", "v=0", kid); rec.Code != http.StatusCreated {
		t.Fatalf("whep: %d %s", rec.Code, rec.Body)
	}
	deletes := func() int {
		e.mu.Lock()
		defer e.mu.Unlock()
		return len(e.deleted)
	}

	// 只收回另一个摄像头的权限：这一路预览不受影响
	setPerms := func(perms []CameraPermission) {
		t.Helper()
		if rec := ts.do(t, req{method: http.MethodPut, path: fmt.Sprintf("/api/v1/users/%d/permissions", m.Id), header: admin,
			body: PermissionList{Permissions: perms}}); rec.Code != http.StatusOK {
			t.Fatalf("set permissions: %d %s", rec.Code, rec.Body)
		}
	}
	setPerms([]CameraPermission{{CameraId: 1, Live: true}})
	if n := deletes(); n != 0 {
		t.Fatalf("unrelated permission change closed %d previews", n)
	}
	// 只留回放权限：预览断开
	setPerms([]CameraPermission{{CameraId: 1, Playback: true}})
	if n := deletes(); n != 1 {
		t.Fatalf("MediaMTX got %d DELETEs after revoking live, want 1", n)
	}
}
