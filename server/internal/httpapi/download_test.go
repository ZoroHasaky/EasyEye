package httpapi

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestDownloadAndroid(t *testing.T) {
	ts := newTestServer(t)
	// 测试服务器没有内置 APK
	if rec := ts.do(t, req{method: http.MethodGet, path: "/download/android"}); rec.Code != http.StatusNotFound {
		t.Fatalf("without apk: %d", rec.Code)
	}
	info := decode[SystemInfo](t, ts.do(t, req{method: http.MethodGet, path: "/api/v1/system/info"}))
	if info.AppVersion != nil || info.MinAppVersion == nil || *info.MinAppVersion != MinAppVersion {
		t.Fatalf("without apk: appVersion %v, minAppVersion %v", info.AppVersion, info.MinAppVersion)
	}

	apk := filepath.Join(t.TempDir(), "easyeye.apk")
	if err := os.WriteFile(apk, []byte("PK\x03\x04 fake apk"), 0o644); err != nil {
		t.Fatal(err)
	}
	ts.s.apkPath = apk
	// 无需登录（docs/03 §9.2）
	rec := ts.do(t, req{method: http.MethodGet, path: "/download/android"})
	if rec.Code != http.StatusOK || rec.Body.String() != "PK\x03\x04 fake apk" {
		t.Fatalf("download: %d %q", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/vnd.android.package-archive" {
		t.Errorf("Content-Type %q", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); cd != `attachment; filename="easyeye.apk"` {
		t.Errorf("Content-Disposition %q", cd)
	}
	info = decode[SystemInfo](t, ts.do(t, req{method: http.MethodGet, path: "/api/v1/system/info"}))
	if info.AppVersion == nil || *info.AppVersion != info.Version {
		t.Fatalf("with apk: appVersion %v, version %s", info.AppVersion, info.Version)
	}

	// 只是一个目录时不算内置了 APK
	ts.s.apkPath = t.TempDir()
	if rec := ts.do(t, req{method: http.MethodGet, path: "/download/android"}); rec.Code != http.StatusNotFound {
		t.Fatalf("directory: %d", rec.Code)
	}
}
