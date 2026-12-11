// Package camera 管理摄像头：RTSP 地址校验、连接测试、增删改查（docs/03 §3）。
package camera

import (
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"easyeye/internal/apierr"
)

const maxURLLen = 1024

// 地址不合规的原因，放在错误的 details.reason 中
const (
	ReasonScheme       = "scheme"        // 不是 rtsp:// 或 rtsps://
	ReasonHost         = "host"          // 缺少主机名，或端口不对
	ReasonCharacters   = "characters"    // 含控制字符或空白字符
	ReasonTooLong      = "too_long"      // 超过 1024 个字符
	ReasonInternalPort = "internal_port" // 指向 EasyEye 自己的内部端口
	ReasonFragment     = "fragment"      // 带 # 片段
)

func invalidURL(field, reason string) error {
	return apierr.New(http.StatusBadRequest, "invalid_stream_url", "invalid stream URL: "+reason).
		WithDetails(map[string]any{"field": field, "reason": reason})
}

// StreamURL 是校验过的摄像头地址，不含账号密码。
type StreamURL struct{ u *url.URL }

func (s StreamURL) String() string {
	if s.u == nil {
		return ""
	}
	return s.u.String()
}

func (s StreamURL) IsZero() bool { return s.u == nil }

// WithCredentials 返回带账号密码的完整地址，账号密码做 URL 编码。只在连接摄像头和生成 MediaMTX 配置时使用。
func (s StreamURL) WithCredentials(username, password string) string {
	if s.u == nil {
		return ""
	}
	c := *s.u
	switch {
	case username != "" || password != "":
		c.User = url.UserPassword(username, password)
	default:
		c.User = nil
	}
	return c.String()
}

// Validator 校验摄像头地址。internalPorts 是只监听 127.0.0.1 的端口，回环地址不能指向它们。
type Validator struct {
	InternalPorts []int
}

// Parse 校验地址，并拆出其中的账号密码（用户常直接粘贴 rtsp://admin:pass@ip/path）。
// field 是出错时 details.field 的值。
func (v Validator) Parse(field, raw string) (s StreamURL, username, password string, err error) {
	raw = strings.TrimSpace(raw)
	if len(raw) > maxURLLen {
		return StreamURL{}, "", "", invalidURL(field, ReasonTooLong)
	}
	if strings.ContainsFunc(raw, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) {
		return StreamURL{}, "", "", invalidURL(field, ReasonCharacters)
	}
	// 先看协议：漏写 rtsp:// 时 url.Parse 会报一个看不懂的错误
	if lower := strings.ToLower(raw); !strings.HasPrefix(lower, "rtsp://") && !strings.HasPrefix(lower, "rtsps://") {
		return StreamURL{}, "", "", invalidURL(field, ReasonScheme)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return StreamURL{}, "", "", invalidURL(field, ReasonHost)
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if u.Fragment != "" || strings.Contains(raw, "#") {
		return StreamURL{}, "", "", invalidURL(field, ReasonFragment)
	}
	host := u.Hostname()
	if host == "" || u.Opaque != "" {
		return StreamURL{}, "", "", invalidURL(field, ReasonHost)
	}
	port := 554
	if u.Scheme == "rtsps" {
		port = 322
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return StreamURL{}, "", "", invalidURL(field, ReasonHost)
		}
		port = n
	}
	if isLoopback(host) && slices.Contains(v.InternalPorts, port) {
		return StreamURL{}, "", "", invalidURL(field, ReasonInternalPort)
	}
	if u.User != nil {
		username = u.User.Username()
		password, _ = u.User.Password()
		u.User = nil
	}
	if u.Path == "" {
		u.Path = "/"
	}
	return StreamURL{u: u}, username, password, nil
}

// MustParse 只用于测试和内部已经校验过的地址。
func MustParse(raw string) StreamURL {
	s, _, _, err := Validator{}.Parse("url", raw)
	if err != nil {
		panic(err)
	}
	return s
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".localhost") {
		return true
	}
	if a, err := netip.ParseAddr(host); err == nil {
		return a.Unmap().IsLoopback() || a.IsUnspecified()
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return false
}
