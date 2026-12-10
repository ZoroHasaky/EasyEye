package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// labConfig 描述 M0 实验台：用哪些摄像头、外部程序在哪里。
type labConfig struct {
	DataDir        string `json:"dataDir"`
	MediaMTX       string `json:"mediamtx"`
	FFmpeg         string `json:"ffmpeg"`
	PortBase       int    `json:"portBase"`
	WebRTCPort     int    `json:"webrtcPort"`
	HTTPPort       int    `json:"httpPort"`
	SegmentMinutes int    `json:"segmentMinutes"`
	// RetentionMinutes 大于 0 时，定期删除早于该时长的录像文件（压力测试时防止写满磁盘）
	RetentionMinutes int `json:"retentionMinutes"`
	// WebRTCInterfaces 只从这些网卡取 ICE 候选地址
	WebRTCInterfaces []string    `json:"webrtcInterfaces"`
	Cameras          []labCamera `json:"cameras"`
}

type labCamera struct {
	ID         int    `json:"id"`
	Name       string `json:"name"`
	Main       string `json:"main"`
	Sub        string `json:"sub"`
	User       string `json:"user"`
	Pass       string `json:"pass"`
	RelayAudio bool   `json:"relayAudio"` // 音频不是 Opus，需要经 ffmpeg 转码（docs/02 §5.2）
}

// loadLabConfig 读取配置。相对路径以配置文件所在目录为基准，${VAR} 从环境变量展开。
func loadLabConfig(path string) (*labConfig, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c labConfig
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	base := filepath.Dir(path)
	abs := func(p string) string {
		if p == "" || filepath.IsAbs(p) {
			return p
		}
		a, _ := filepath.Abs(filepath.Join(base, p))
		return a
	}
	c.DataDir, c.MediaMTX, c.FFmpeg = abs(c.DataDir), abs(c.MediaMTX), abs(c.FFmpeg)
	for i := range c.Cameras {
		cam := &c.Cameras[i]
		cam.Main, cam.Sub = os.ExpandEnv(cam.Main), os.ExpandEnv(cam.Sub)
		cam.User, cam.Pass = os.ExpandEnv(cam.User), os.ExpandEnv(cam.Pass)
		if strings.Contains(cam.Main+cam.Sub, "${") || strings.Contains(cam.Main, "://:") {
			return nil, fmt.Errorf("camera %d: unresolved variables, load dev/.env.local first", cam.ID)
		}
	}
	return &c, nil
}

// sourceURL 把账号密码以 URL 编码的方式放进地址（docs/03 §3.1）。
func (c labCamera) sourceURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	if u.Scheme != "rtsp" && u.Scheme != "rtsps" {
		return "", fmt.Errorf("unsupported scheme %q", u.Scheme)
	}
	if c.User != "" {
		u.User = url.UserPassword(c.User, c.Pass)
	}
	return u.String(), nil
}

func mainPath(id int) string   { return fmt.Sprintf("cam_%d_main", id) }
func srcPath(id int) string    { return fmt.Sprintf("cam_%d_main_src", id) }
func subPath(id int) string    { return fmt.Sprintf("cam_%d_sub", id) }
func slash(p string) string    { return filepath.ToSlash(p) }
func mustAbs(p string) string  { a, _ := filepath.Abs(p); return a }
func ensureDir(p string) error { return os.MkdirAll(p, 0o750) }
func writeSecret(p string, b []byte) error {
	return os.WriteFile(p, b, 0o600)
}
