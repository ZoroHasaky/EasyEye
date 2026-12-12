package httpapi

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"

	"easyeye/internal/auth"
	"easyeye/internal/camera"
	"easyeye/internal/db"
	"easyeye/internal/identity"
	"easyeye/internal/mtx"
	"easyeye/internal/secrets"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

const password = "kitchen-window-42"

type testServer struct {
	s    *Server
	h    http.Handler
	code string
}

func newTestServer(t *testing.T, trusted ...netip.Prefix) *testServer {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	d, err := db.Open(ctx, filepath.Join(dir, "easyeye.db"), quiet)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	sec, err := secrets.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	key, err := sec.IdentityKey()
	if err != nil {
		t.Fatal(err)
	}
	ident, err := identity.Load(ctx, d, key)
	if err != nil {
		t.Fatal(err)
	}
	a := auth.NewService(d, sec, quiet)
	code, err := a.Init(ctx)
	if err != nil {
		t.Fatal(err)
	}
	mk, err := sec.MasterKey()
	if err != nil {
		t.Fatal(err)
	}
	box, err := secrets.NewBox(mk)
	if err != nil {
		t.Fatal(err)
	}
	cams := camera.NewService(d, box, camera.Validator{InternalPorts: mtx.PortsFromBase(18000, 8189).LoopbackOnly()})
	s := NewServer(Deps{DB: d, Auth: a, Cameras: cams, Identity: ident, Log: quiet, RecordingsDir: dir, DefaultTimezone: "Asia/Shanghai"})
	return &testServer{s: s, h: NewRouter(s, trusted), code: code}
}

type req struct {
	method, path string
	body         any
	cookies      []*http.Cookie
	header       map[string]string
	remote       string
}

func (ts *testServer) do(t *testing.T, r req) *httptest.ResponseRecorder {
	t.Helper()
	var body io.Reader
	if r.body != nil {
		b, err := json.Marshal(r.body)
		if err != nil {
			t.Fatal(err)
		}
		body = bytes.NewReader(b)
	}
	hr := httptest.NewRequest(r.method, r.path, body)
	if r.body != nil {
		hr.Header.Set("Content-Type", "application/json")
	}
	for _, c := range r.cookies {
		hr.AddCookie(c)
	}
	for k, v := range r.header {
		hr.Header.Set(k, v)
	}
	if r.remote != "" {
		hr.RemoteAddr = r.remote
	}
	rec := httptest.NewRecorder()
	ts.h.ServeHTTP(rec, hr)
	return rec
}

func (ts *testServer) setup(t *testing.T) {
	t.Helper()
	rec := ts.do(t, req{method: http.MethodPost, path: "/api/v1/setup", body: SetupRequest{
		SetupCode: ts.code, Username: "admin", Password: password, Timezone: "Asia/Shanghai",
	}})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("setup: %d %s", rec.Code, rec.Body)
	}
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("not an error body: %q (%v)", rec.Body, err)
	}
	return body.Error.Code
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body, err)
	}
	return v
}

func cookie(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestSystemInfo(t *testing.T) {
	ts := newTestServer(t)
	// httptest 默认的来源地址 192.0.2.1 属于公网地址段，这里模拟局域网内的请求
	rec := ts.do(t, req{method: http.MethodGet, path: "/api/v1/system/info", remote: "192.168.1.20:5000"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	info := decode[SystemInfo](t, rec)
	if info.ApiVersion != 1 || info.Name != auth.DefaultServerName || info.Version == "" || !info.SetupRequired ||
		info.ServerId.String() != ts.s.identity.ID || info.Fingerprint != ts.s.identity.Fingerprint || info.Signature != nil {
		t.Fatalf("unexpected info: %+v", info)
	}
	if info.Connection.External || info.Connection.Secure {
		t.Fatalf("test request is local plain HTTP: %+v", info.Connection)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control %q", cc)
	}

	// App 的验证方式（docs/05 §3.2）
	nb := make([]byte, 16)
	rand.Read(nb)
	nonce := base64.RawURLEncoding.EncodeToString(nb)
	info = decode[SystemInfo](t, ts.do(t, req{method: http.MethodGet, path: "/api/v1/system/info?nonce=" + nonce}))
	der, _ := base64.StdEncoding.DecodeString(info.PublicKey)
	pub, err := x509.ParsePKIXPublicKey(der)
	if err != nil || info.Signature == nil {
		t.Fatalf("public key %v, signature %v", err, info.Signature)
	}
	sig, _ := base64.StdEncoding.DecodeString(*info.Signature)
	digest := sha256.Sum256([]byte("easyeye-info-v1|" + nonce + "|" + info.ServerId.String()))
	if !ecdsa.VerifyASN1(pub.(*ecdsa.PublicKey), digest[:], sig) {
		t.Fatal("signature does not verify")
	}

	rec = ts.do(t, req{method: http.MethodGet, path: "/api/v1/system/info?nonce=" + strings.Repeat("A", 22) + "!"})
	if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "bad_request" {
		t.Fatalf("bad nonce: %d %s", rec.Code, rec.Body)
	}

	ts.setup(t)
	if info := decode[SystemInfo](t, ts.do(t, req{method: http.MethodGet, path: "/api/v1/system/info"})); info.SetupRequired {
		t.Fatal("setupRequired should be false after setup")
	}
}

func TestExternalAndSecure(t *testing.T) {
	ts := newTestServer(t, netip.MustParsePrefix("172.17.0.1/32"))
	info := decode[SystemInfo](t, ts.do(t, req{method: http.MethodGet, path: "/api/v1/system/info", remote: "203.0.113.9:4000"}))
	if !info.Connection.External || info.Connection.Secure {
		t.Fatalf("public client over http: %+v", info.Connection)
	}
	info = decode[SystemInfo](t, ts.do(t, req{method: http.MethodGet, path: "/api/v1/system/info", remote: "172.17.0.1:4000",
		header: map[string]string{"X-Forwarded-For": "203.0.113.9", "X-Forwarded-Proto": "https"}}))
	if !info.Connection.External || !info.Connection.Secure {
		t.Fatalf("public client via https proxy: %+v", info.Connection)
	}
	// 外网访问设置中的地址：经 frp 转发时来源 IP 是内网地址
	if err := ts.s.db.PutSetting(context.Background(), settingExternalHosts, []string{"home.example.com:18800"}); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodGet, "http://home.example.com:18800/api/v1/system/info", nil)
	rec := httptest.NewRecorder()
	ts.h.ServeHTTP(rec, r)
	if info := decode[SystemInfo](t, rec); !info.Connection.External {
		t.Fatalf("configured external host: %+v", info.Connection)
	}
}

func TestSetupGating(t *testing.T) {
	ts := newTestServer(t)
	rec := ts.do(t, req{method: http.MethodGet, path: "/api/v1/me"})
	if rec.Code != http.StatusServiceUnavailable || errorCode(t, rec) != "setup_required" {
		t.Fatalf("/me before setup: %d %s", rec.Code, rec.Body)
	}
	rec = ts.do(t, req{method: http.MethodPost, path: "/api/v1/auth/login", body: LoginRequest{Username: "admin", Password: password, Client: LoginRequestClientWeb}})
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("login before setup: %d", rec.Code)
	}
	st := decode[SetupStatus](t, ts.do(t, req{method: http.MethodGet, path: "/api/v1/setup/status"}))
	if !st.SetupRequired || st.RecordingsDir == nil || st.DefaultTimezone == nil || *st.DefaultTimezone != "Asia/Shanghai" ||
		st.CodeLocked == nil || *st.CodeLocked || st.Storage == nil || st.Storage.TotalBytes <= 0 {
		t.Fatalf("setup status: %+v", st)
	}

	rec = ts.do(t, req{method: http.MethodPost, path: "/api/v1/setup", body: SetupRequest{SetupCode: "nope", Username: "admin", Password: password, Timezone: "UTC"}})
	if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "setup_code_invalid" {
		t.Fatalf("wrong code: %d %s", rec.Code, rec.Body)
	}
	ts.setup(t)

	rec = ts.do(t, req{method: http.MethodGet, path: "/api/v1/setup/status"})
	if strings.Contains(rec.Body.String(), "recordingsDir") || decode[SetupStatus](t, rec).SetupRequired {
		t.Fatalf("after setup the status must not expose details: %s", rec.Body)
	}
	rec = ts.do(t, req{method: http.MethodPost, path: "/api/v1/setup", body: SetupRequest{SetupCode: ts.code, Username: "x", Password: password, Timezone: "UTC"}})
	if rec.Code != http.StatusConflict || errorCode(t, rec) != "already_setup" {
		t.Fatalf("second setup: %d %s", rec.Code, rec.Body)
	}
	rec = ts.do(t, req{method: http.MethodGet, path: "/api/v1/me"})
	if rec.Code != http.StatusUnauthorized || errorCode(t, rec) != "unauthorized" {
		t.Fatalf("/me without login: %d %s", rec.Code, rec.Body)
	}
}

func TestWebLoginFlow(t *testing.T) {
	ts := newTestServer(t)
	ts.setup(t)

	rec := ts.do(t, req{method: http.MethodPost, path: "/api/v1/auth/login",
		body: LoginRequest{Username: "admin", Password: "wrong-password-1", Client: LoginRequestClientWeb}})
	if rec.Code != http.StatusUnauthorized || errorCode(t, rec) != "invalid_credentials" {
		t.Fatalf("wrong password: %d %s", rec.Code, rec.Body)
	}

	rec = ts.do(t, req{method: http.MethodPost, path: "/api/v1/auth/login",
		body: LoginRequest{Username: "Admin", Password: password, Client: LoginRequestClientWeb}})
	if rec.Code != http.StatusOK {
		t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}
	if res := decode[LoginResponse](t, rec); res.User.Username != "admin" || res.User.Role != UserRoleAdmin || res.Tokens != nil {
		t.Fatalf("web login must not return tokens in the body: %+v", res)
	}
	sess, csrf := cookie(rec, sessionCookie), cookie(rec, csrfCookie)
	if sess == nil || !sess.HttpOnly || sess.SameSite != http.SameSiteLaxMode || sess.Secure || sess.MaxAge < 6*24*3600 {
		t.Fatalf("session cookie %+v", sess)
	}
	if csrf == nil || csrf.HttpOnly || csrf.Value == "" {
		t.Fatalf("csrf cookie %+v", csrf)
	}
	cookies := []*http.Cookie{sess, csrf}

	rec = ts.do(t, req{method: http.MethodGet, path: "/api/v1/me", cookies: cookies})
	if rec.Code != http.StatusOK || decode[User](t, rec).Username != "admin" {
		t.Fatalf("/me: %d %s", rec.Code, rec.Body)
	}

	for _, h := range []map[string]string{nil, {csrfHeader: "forged"}} {
		rec = ts.do(t, req{method: http.MethodPost, path: "/api/v1/auth/logout", cookies: cookies, header: h})
		if rec.Code != http.StatusForbidden || errorCode(t, rec) != "csrf_failed" {
			t.Fatalf("logout without valid CSRF (%v): %d %s", h, rec.Code, rec.Body)
		}
	}
	rec = ts.do(t, req{method: http.MethodPost, path: "/api/v1/auth/logout", cookies: cookies, header: map[string]string{csrfHeader: csrf.Value}})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("logout: %d %s", rec.Code, rec.Body)
	}
	if c := cookie(rec, sessionCookie); c == nil || c.MaxAge >= 0 {
		t.Fatalf("logout should clear the session cookie: %+v", c)
	}
	rec = ts.do(t, req{method: http.MethodGet, path: "/api/v1/me", cookies: cookies})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("/me after logout: %d", rec.Code)
	}
	if c := cookie(rec, sessionCookie); c == nil || c.MaxAge >= 0 {
		t.Fatal("a stale session cookie should be cleared")
	}
}

func TestSecureCookieBehindHTTPSProxy(t *testing.T) {
	ts := newTestServer(t, netip.MustParsePrefix("172.17.0.1/32"))
	ts.setup(t)
	rec := ts.do(t, req{method: http.MethodPost, path: "/api/v1/auth/login", remote: "172.17.0.1:5000",
		header: map[string]string{"X-Forwarded-Proto": "https", "X-Forwarded-For": "198.51.100.4"},
		body:   LoginRequest{Username: "admin", Password: password, Client: LoginRequestClientWeb}})
	if c := cookie(rec, sessionCookie); rec.Code != http.StatusOK || c == nil || !c.Secure {
		t.Fatalf("cookie behind https proxy: %d %+v", rec.Code, c)
	}
}

func TestAndroidLoginFlow(t *testing.T) {
	ts := newTestServer(t)
	ts.setup(t)
	device := "Pixel 9"
	rec := ts.do(t, req{method: http.MethodPost, path: "/api/v1/auth/login",
		body: LoginRequest{Username: "admin", Password: password, Client: LoginRequestClientAndroid, DeviceName: &device}})
	if rec.Code != http.StatusOK || cookie(rec, sessionCookie) != nil {
		t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}
	t1 := decode[LoginResponse](t, rec).Tokens
	if t1 == nil || t1.AccessToken == "" || t1.RefreshToken == "" {
		t.Fatalf("tokens %+v", t1)
	}
	bearer := func(tok string) map[string]string { return map[string]string{"Authorization": "Bearer " + tok} }

	if rec := ts.do(t, req{method: http.MethodGet, path: "/api/v1/me", header: bearer(t1.AccessToken)}); rec.Code != http.StatusOK {
		t.Fatalf("/me: %d %s", rec.Code, rec.Body)
	}
	rec = ts.do(t, req{method: http.MethodPost, path: "/api/v1/auth/refresh", body: RefreshRequest{RefreshToken: t1.RefreshToken}})
	if rec.Code != http.StatusOK {
		t.Fatalf("refresh: %d %s", rec.Code, rec.Body)
	}
	t2 := decode[TokenPair](t, rec)
	if rec := ts.do(t, req{method: http.MethodGet, path: "/api/v1/me", header: bearer(t1.AccessToken)}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old access token after refresh: %d", rec.Code)
	}
	if rec := ts.do(t, req{method: http.MethodGet, path: "/api/v1/me", header: map[string]string{"Authorization": "Basic abc"}}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("non-bearer authorization: %d", rec.Code)
	}
	// Bearer 请求不需要 CSRF 头
	if rec := ts.do(t, req{method: http.MethodPost, path: "/api/v1/auth/logout", header: bearer(t2.AccessToken)}); rec.Code != http.StatusNoContent {
		t.Fatalf("logout: %d %s", rec.Code, rec.Body)
	}
	if rec := ts.do(t, req{method: http.MethodPost, path: "/api/v1/auth/refresh", body: RefreshRequest{RefreshToken: t2.RefreshToken}}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("refresh after logout: %d", rec.Code)
	}
}

func TestErrorBodies(t *testing.T) {
	ts := newTestServer(t)
	for _, tc := range []struct {
		method, path string
		status       int
		code         string
	}{
		{http.MethodGet, "/api/v1/nope", http.StatusNotFound, "not_found"},
		{http.MethodPost, "/api/v1/system/info", http.StatusMethodNotAllowed, "method_not_allowed"},
	} {
		rec := ts.do(t, req{method: tc.method, path: tc.path})
		if rec.Code != tc.status || errorCode(t, rec) != tc.code {
			t.Errorf("%s %s: status %d body %s", tc.method, tc.path, rec.Code, rec.Body)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
			t.Errorf("%s %s: Content-Type %q", tc.method, tc.path, ct)
		}
	}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/setup", strings.NewReader("{not json"))
	r.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	ts.h.ServeHTTP(rec, r)
	if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "bad_request" {
		t.Errorf("malformed JSON: %d %s", rec.Code, rec.Body)
	}
	r = httptest.NewRequest(http.MethodPost, "/api/v1/setup", strings.NewReader(`{"setupCode":"`+strings.Repeat("a", maxBodyBytes)+`"}`))
	r.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	ts.h.ServeHTTP(rec, r)
	if rec.Code != http.StatusRequestEntityTooLarge || errorCode(t, rec) != "payload_too_large" {
		t.Errorf("oversized body: %d %s", rec.Code, rec.Body)
	}
}

func TestDatabaseErrorIsInternal(t *testing.T) {
	ts := newTestServer(t)
	ts.s.db.Close() // 之后的查询都会失败
	rec := ts.do(t, req{method: http.MethodGet, path: "/api/v1/system/info"})
	if rec.Code != http.StatusInternalServerError || errorCode(t, rec) != "internal" {
		t.Fatalf("status %d body %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "closed") {
		t.Fatalf("internal error details leaked: %s", rec.Body)
	}
}

func TestHealthz(t *testing.T) {
	ts := newTestServer(t)
	rec := ts.do(t, req{method: http.MethodGet, path: "/healthz"})
	if rec.Code != http.StatusOK || rec.Body.String() != "ok\n" {
		t.Fatalf("status %d body %q", rec.Code, rec.Body)
	}
	ts.s.db.Close()
	rec = ts.do(t, req{method: http.MethodGet, path: "/healthz"})
	if rec.Code != http.StatusServiceUnavailable || rec.Body.String() != "unhealthy\n" {
		t.Fatalf("status %d body %q", rec.Code, rec.Body)
	}
}

func TestSecurityHeaders(t *testing.T) {
	ts := newTestServer(t)
	for _, path := range []string{"/api/v1/system/info", "/live", "/healthz"} {
		rec := ts.do(t, req{method: http.MethodGet, path: path})
		hd := rec.Header()
		if !strings.Contains(hd.Get("Content-Security-Policy"), "frame-ancestors 'none'") ||
			hd.Get("X-Content-Type-Options") != "nosniff" || hd.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s: missing security headers: %v", path, hd)
		}
	}
}

// 公开的写接口只接受 JSON，防止跨站表单用受害者的浏览器登录攻击者的账号（login CSRF）。
func TestPublicWritesRequireJSON(t *testing.T) {
	ts := newTestServer(t)
	ts.setup(t)
	body := `{"username":"admin","password":"` + password + `","client":"web"}`
	for _, ct := range []string{"text/plain", "application/x-www-form-urlencoded", ""} {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(body))
		if ct != "" {
			r.Header.Set("Content-Type", ct)
		}
		rec := httptest.NewRecorder()
		ts.h.ServeHTTP(rec, r)
		if rec.Code != http.StatusUnsupportedMediaType || rec.Header().Get("Set-Cookie") != "" {
			t.Fatalf("login with %q: %d %s", ct, rec.Code, rec.Body)
		}
	}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json; charset=utf-8")
	rec := httptest.NewRecorder()
	ts.h.ServeHTTP(rec, r)
	if rec.Code != http.StatusOK {
		t.Fatalf("json login: %d %s", rec.Code, rec.Body)
	}
}
