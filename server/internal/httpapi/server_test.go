package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"easyeye/internal/db"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func newTestServer(t *testing.T) (*Server, http.Handler) {
	t.Helper()
	d, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "easyeye.db"), quiet)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	s := NewServer(d, quiet)
	return s, NewRouter(s, nil)
}

func do(t *testing.T, h http.Handler, method, path string, body io.Reader) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, body))
	return rec
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("not an error body: %q (%v)", rec.Body, err)
	}
	return body.Error.Code
}

func TestSystemInfo(t *testing.T) {
	s, h := newTestServer(t)
	rec := do(t, h, http.MethodGet, "/api/v1/system/info", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var info SystemInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	if info.ApiVersion != 1 || info.Name != defaultServerName || info.Version == "" || !info.SetupRequired {
		t.Fatalf("unexpected info: %+v", info)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control %q", cc)
	}

	if err := s.db.PutSetting(context.Background(), settingServerName, "我的家"); err != nil {
		t.Fatal(err)
	}
	rec = do(t, h, http.MethodGet, "/api/v1/system/info", nil)
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil || info.Name != "我的家" {
		t.Fatalf("name from settings: %+v (err %v)", info, err)
	}
}

func TestErrorBodies(t *testing.T) {
	_, h := newTestServer(t)
	for _, tc := range []struct {
		method, path string
		status       int
		code         string
	}{
		{http.MethodGet, "/api/v1/nope", http.StatusNotFound, "not_found"},
		{http.MethodPost, "/api/v1/system/info", http.StatusMethodNotAllowed, "method_not_allowed"},
	} {
		rec := do(t, h, tc.method, tc.path, nil)
		if rec.Code != tc.status || errorCode(t, rec) != tc.code {
			t.Errorf("%s %s: status %d body %s", tc.method, tc.path, rec.Code, rec.Body)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
			t.Errorf("%s %s: Content-Type %q", tc.method, tc.path, ct)
		}
	}
}

func TestDatabaseErrorIsInternal(t *testing.T) {
	s, h := newTestServer(t)
	s.db.Close() // 之后的查询都会失败
	rec := do(t, h, http.MethodGet, "/api/v1/system/info", nil)
	if rec.Code != http.StatusInternalServerError || errorCode(t, rec) != "internal" {
		t.Fatalf("status %d body %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "closed") {
		t.Fatalf("internal error details leaked: %s", rec.Body)
	}
}

func TestHealthz(t *testing.T) {
	s, h := newTestServer(t)
	rec := do(t, h, http.MethodGet, "/healthz", nil)
	if rec.Code != http.StatusOK || rec.Body.String() != "ok\n" {
		t.Fatalf("status %d body %q", rec.Code, rec.Body)
	}
	s.db.Close()
	rec = do(t, h, http.MethodGet, "/healthz", nil)
	if rec.Code != http.StatusServiceUnavailable || rec.Body.String() != "unhealthy\n" {
		t.Fatalf("status %d body %q", rec.Code, rec.Body)
	}
}

func TestSecurityHeaders(t *testing.T) {
	_, h := newTestServer(t)
	for _, path := range []string{"/api/v1/system/info", "/live", "/healthz"} {
		rec := do(t, h, http.MethodGet, path, nil)
		hd := rec.Header()
		if !strings.Contains(hd.Get("Content-Security-Policy"), "frame-ancestors 'none'") ||
			hd.Get("X-Content-Type-Options") != "nosniff" || hd.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s: missing security headers: %v", path, hd)
		}
	}
}
