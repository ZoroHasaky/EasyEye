package logging

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

func TestRedact(t *testing.T) {
	cases := map[string]string{
		"rtsp://admin:s3cret@192.168.1.64:554/Streaming/Channels/101": "rtsp://***@192.168.1.64:554/Streaming/Channels/101",
		"pull rtsp://u:p%40ss@cam/x failed":                           "pull rtsp://***@cam/x failed",
		"RTSPS://user:pa:ss@h/p":                                      "RTSPS://***@h/p",
		"http://admin@10.0.0.2/onvif":                                 "http://***@10.0.0.2/onvif",
		"rtsp://192.168.1.64:554/stream":                              "rtsp://192.168.1.64:554/stream",
		"no url here":                                                 "no url here",
		// MediaMTX、ffmpeg 的输出中可能带令牌参数和认证头
		"GET /cam_1_main/index.m3u8?token=abc123&x=1": "GET /cam_1_main/index.m3u8?token=***&x=1",
		"url /x?a=1&access_token=eyJh.b.c done":       "url /x?a=1&access_token=*** done",
		"header Authorization: Bearer s3cretTok more": "header Authorization: *** more",
		`req {"authorization":"Basic dXNlcjpwYXNz"}`:  `req {"authorization":"***"}`,
		"Cookie: easyeye_session=abcdef; other":       "Cookie: ***; other",
		"tokens counted: 3":                           "tokens counted: 3",
	}
	for in, want := range cases {
		if got := Redact(in); got != want {
			t.Errorf("Redact(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLoggerRedactsEverything(t *testing.T) {
	var buf bytes.Buffer
	log := New(&buf, slog.LevelDebug).With("source", "rtsp://a:b@cam1/main")
	log.Info("open rtsp://admin:hunter2@cam2/sub",
		"password", "hunter2",
		"err", errors.New("dial rtsp://admin:hunter2@cam3: refused"),
		slog.Group("cam", "url", "rtsp://x:y@cam4/z"),
	)
	out := buf.String()
	for _, secret := range []string{"hunter2", "a:b@", "x:y@"} {
		if strings.Contains(out, secret) {
			t.Fatalf("log leaked %q: %s", secret, out)
		}
	}
	if !strings.Contains(out, "rtsp://***@cam2/sub") || !strings.Contains(out, "password=***") {
		t.Fatalf("unexpected output: %s", out)
	}
}
