package config

import (
	"log/slog"
	"net/netip"
	"testing"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestDefaults(t *testing.T) {
	c, err := parse(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTPPort != 8800 || c.DataDir != "/data" || c.RecordingsDir != "/recordings" || c.LogLevel != slog.LevelInfo ||
		c.MediaMTX != "mediamtx" || c.FFmpeg != "ffmpeg" || c.RunDir != "/run/easyeye" {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	c, err = parse(env(map[string]string{"EASYEYE_MEDIAMTX": "/opt/mtx", "EASYEYE_FFMPEG": "/opt/ffmpeg", "EASYEYE_RUN_DIR": "/tmp/r"}))
	if err != nil || c.MediaMTX != "/opt/mtx" || c.FFmpeg != "/opt/ffmpeg" || c.RunDir != "/tmp/r" {
		t.Fatalf("binary overrides: %+v %v", c, err)
	}
}

func TestOverrides(t *testing.T) {
	c, err := parse(env(map[string]string{
		"EASYEYE_HTTP_PORT":      "9000",
		"EASYEYE_DATA_DIR":       "/tmp/d",
		"EASYEYE_RECORDINGS_DIR": "/tmp/r",
		"EASYEYE_LOG_LEVEL":      "debug",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTPPort != 9000 || c.DataDir != "/tmp/d" || c.RecordingsDir != "/tmp/r" || c.LogLevel != slog.LevelDebug {
		t.Fatalf("overrides not applied: %+v", c)
	}
}

func TestPortsAndProxies(t *testing.T) {
	c, err := parse(env(map[string]string{
		"EASYEYE_WEBRTC_PORT":     "9189",
		"EASYEYE_MTX_PORT_BASE":   "28000",
		"EASYEYE_TRUSTED_PROXIES": "172.17.0.1, 10.0.0.0/8 ,::1,,::ffff:192.168.1.9",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.WebRTCPort != 9189 || c.MTXPortBase != 28000 {
		t.Fatalf("ports not applied: %+v", c)
	}
	want := []string{"172.17.0.1/32", "10.0.0.0/8", "::1/128", "192.168.1.9/32"}
	if len(c.TrustedProxies) != len(want) {
		t.Fatalf("proxies %v, want %v", c.TrustedProxies, want)
	}
	for i, p := range c.TrustedProxies {
		if p.String() != want[i] {
			t.Errorf("proxy %d = %s, want %s", i, p, want[i])
		}
	}
	if !c.TrustedProxies[1].Contains(netip.MustParseAddr("10.1.2.3")) {
		t.Error("10.0.0.0/8 should contain 10.1.2.3")
	}
}

func TestInvalid(t *testing.T) {
	for _, m := range []map[string]string{
		{"EASYEYE_HTTP_PORT": "0"},
		{"EASYEYE_HTTP_PORT": "70000"},
		{"EASYEYE_HTTP_PORT": "abc"},
		{"EASYEYE_WEBRTC_PORT": "-1"},
		{"EASYEYE_MTX_PORT_BASE": "80"},
		{"EASYEYE_MTX_PORT_BASE": "64000"},
		{"EASYEYE_LOG_LEVEL": "loud"},
		{"EASYEYE_TRUSTED_PROXIES": "proxy.local"},
		{"EASYEYE_TRUSTED_PROXIES": "10.0.0.0/33"},
	} {
		if _, err := parse(env(m)); err == nil {
			t.Errorf("expected error for %v", m)
		}
	}
}

func TestWebRTCHosts(t *testing.T) {
	c, err := parse(env(map[string]string{"EASYEYE_WEBRTC_HOSTS": " 192.168.1.20, nas.example.com ,[fd00::5],"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.WebRTCHosts) != 3 || c.WebRTCHosts[0] != "192.168.1.20" || c.WebRTCHosts[1] != "nas.example.com" || c.WebRTCHosts[2] != "fd00::5" {
		t.Fatalf("hosts: %q", c.WebRTCHosts)
	}
	// 带端口或网址的写法是常见的填错
	for _, bad := range []string{"192.168.1.20:8189", "http://nas.example.com", "[::1]:8189", "nas example"} {
		if _, err := parse(env(map[string]string{"EASYEYE_WEBRTC_HOSTS": bad})); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
