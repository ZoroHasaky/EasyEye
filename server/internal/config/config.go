// Package config 从环境变量读取启动配置（docs/03 §11.1）。其余设置保存在数据库中。
package config

import (
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var hostName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,62}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,62}[A-Za-z0-9])?)*$`)

// maxPortOffset 是内部端口相对基准值的最大偏移（mtx.PortsFromBase 中的控制 API 端口）。
const maxPortOffset = 1997

type Config struct {
	HTTPPort      int
	WebRTCPort    int
	MTXPortBase   int
	DataDir       string
	RecordingsDir string
	LogLevel      slog.Level
	// TrustedProxies 中的地址发来的 X-Forwarded-For 才被采信（docs/04 §4.2）。
	TrustedProxies []netip.Prefix
	// WebRTCHosts 是额外的 WebRTC 候选地址（IP 或域名）。bridge 网络下容器拿不到宿主机的局域网 IP，
	// 必须在这里填写（docs/02 §4.4）
	WebRTCHosts []string
	// MediaMTX、FFmpeg 是可执行文件，默认在 PATH 中查找
	MediaMTX string
	FFmpeg   string
	// RunDir 存放生成的 mediamtx.yml（含摄像头密码），应在 tmpfs 上
	RunDir string
	// APKPath 是镜像内置的 Android App（docs/05 §3.6），由 /download/android 提供
	APKPath string
}

func FromEnv() (Config, error) {
	return parse(os.Getenv)
}

func parse(getenv func(string) string) (Config, error) {
	c := Config{
		HTTPPort:      8800,
		WebRTCPort:    8189,
		MTXPortBase:   18000,
		DataDir:       "/data",
		RecordingsDir: "/recordings",
		LogLevel:      slog.LevelInfo,
		MediaMTX:      "mediamtx",
		FFmpeg:        "ffmpeg",
		RunDir:        "/run/easyeye",
		APKPath:       "/usr/share/easyeye/easyeye.apk",
	}
	for key, dst := range map[string]*string{
		"EASYEYE_MEDIAMTX": &c.MediaMTX, "EASYEYE_FFMPEG": &c.FFmpeg, "EASYEYE_RUN_DIR": &c.RunDir, "EASYEYE_APK": &c.APKPath,
	} {
		if v := getenv(key); v != "" {
			*dst = v
		}
	}
	if err := port(getenv, "EASYEYE_HTTP_PORT", 1, 65535, &c.HTTPPort); err != nil {
		return Config{}, err
	}
	if err := port(getenv, "EASYEYE_WEBRTC_PORT", 1, 65535, &c.WebRTCPort); err != nil {
		return Config{}, err
	}
	if err := port(getenv, "EASYEYE_MTX_PORT_BASE", 1024, 65535-maxPortOffset, &c.MTXPortBase); err != nil {
		return Config{}, err
	}
	if v := getenv("EASYEYE_DATA_DIR"); v != "" {
		c.DataDir = v
	}
	if v := getenv("EASYEYE_RECORDINGS_DIR"); v != "" {
		c.RecordingsDir = v
	}
	if v := getenv("EASYEYE_LOG_LEVEL"); v != "" {
		if err := c.LogLevel.UnmarshalText([]byte(strings.ToUpper(v))); err != nil {
			return Config{}, fmt.Errorf("EASYEYE_LOG_LEVEL: %w", err)
		}
	}
	for _, h := range strings.Split(getenv("EASYEYE_WEBRTC_HOSTS"), ",") {
		if h = strings.TrimSpace(h); h == "" {
			continue
		}
		if a, err := netip.ParseAddr(strings.TrimSuffix(strings.TrimPrefix(h, "["), "]")); err == nil {
			c.WebRTCHosts = append(c.WebRTCHosts, a.String())
		} else if hostName.MatchString(h) {
			c.WebRTCHosts = append(c.WebRTCHosts, h)
		} else {
			// 常见的填错是带了端口或 http://
			return Config{}, fmt.Errorf("EASYEYE_WEBRTC_HOSTS: %q is not an IP address or host name (no port, no scheme)", h)
		}
	}
	if v := getenv("EASYEYE_TRUSTED_PROXIES"); v != "" {
		for _, s := range strings.Split(v, ",") {
			s = strings.TrimSpace(s)
			if s == "" {
				continue
			}
			p, err := parsePrefix(s)
			if err != nil {
				return Config{}, fmt.Errorf("EASYEYE_TRUSTED_PROXIES: %w", err)
			}
			c.TrustedProxies = append(c.TrustedProxies, p)
		}
	}
	return c, nil
}

func port(getenv func(string) string, key string, lo, hi int, dst *int) error {
	v := getenv(key)
	if v == "" {
		return nil
	}
	p, err := strconv.Atoi(v)
	if err != nil || p < lo || p > hi {
		return fmt.Errorf("%s: invalid port %q (allowed %d-%d)", key, v, lo, hi)
	}
	*dst = p
	return nil
}

// parsePrefix 接受单个 IP（视为 /32 或 /128）或 CIDR 网段。
func parsePrefix(s string) (netip.Prefix, error) {
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return netip.Prefix{}, err
		}
		return p.Masked(), nil
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, err
	}
	a = a.Unmap()
	return netip.PrefixFrom(a, a.BitLen()), nil
}

func (c Config) HTTPAddr() string {
	return fmt.Sprintf(":%d", c.HTTPPort)
}

// DBPath 是 SQLite 数据库文件的位置。
func (c Config) DBPath() string {
	return filepath.Join(c.DataDir, "easyeye.db")
}
