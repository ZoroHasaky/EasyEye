package httpapi

import (
	"net/http"
	"os"
	"time"
)

// MinAppVersion 是这个版本的服务器要求的 App 最低版本（docs/05 §3.6）。接口有不兼容的改动时提高。
const MinAppVersion = "0.0.0"

// apkName 是下载时保存的文件名
const apkName = "easyeye.apk"

// apkAvailable 判断镜像中是否内置了 APK。开发环境和测试中通常没有。
func (s *Server) apkAvailable() bool {
	if s.apkPath == "" {
		return false
	}
	st, err := os.Stat(s.apkPath)
	return err == nil && st.Mode().IsRegular()
}

// downloadAndroid 提供镜像内置的 APK（docs/03 §9.2）。无需登录：开源 APK，不含敏感信息。
// 没有内置 APK 时返回 404。
func (s *Server) downloadAndroid(w http.ResponseWriter, r *http.Request) {
	f, err := os.Open(s.apkPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.android.package-archive")
	w.Header().Set("Content-Disposition", `attachment; filename="`+apkName+`"`)
	// 升级服务器后 APK 跟着换，不能长期缓存
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, apkName, st.ModTime().Truncate(time.Second), f)
}

func ptr[T any](v T) *T { return &v }
