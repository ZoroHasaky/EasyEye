package camera

import (
	"errors"
	"strings"
	"testing"
	"unicode"

	"easyeye/internal/apierr"
)

func reason(err error) string {
	var e *apierr.Error
	if errors.As(err, &e) {
		r, _ := e.Details["reason"].(string)
		return r
	}
	return ""
}

func TestParse(t *testing.T) {
	v := Validator{InternalPorts: []int{18554, 18888}}
	for _, tc := range []struct {
		in, want, user, pass, reason string
	}{
		{in: "rtsp://192.168.1.64:554/Streaming/Channels/101", want: "rtsp://192.168.1.64:554/Streaming/Channels/101"},
		{in: "  RTSP://cam.local/live  ", want: "rtsp://cam.local/live"},
		{in: "rtsp://192.168.1.64", want: "rtsp://192.168.1.64/"},
		{in: "rtsp://192.168.1.10:554/cam/realmonitor?channel=1&subtype=0", want: "rtsp://192.168.1.10:554/cam/realmonitor?channel=1&subtype=0"},
		{in: "rtsp://admin:p%40ss%3Aw0rd@192.168.10.93:554/stream1", want: "rtsp://192.168.10.93:554/stream1", user: "admin", pass: "p@ss:w0rd"},
		{in: "rtsp://admin@192.168.10.93/stream1", want: "rtsp://192.168.10.93/stream1", user: "admin"},
		{in: "rtsps://[fd00::5]:322/live", want: "rtsps://[fd00::5]:322/live"},
		// 回环地址上的普通端口允许（本机 go2rtc），内部端口不允许
		{in: "rtsp://127.0.0.1:8554/garage", want: "rtsp://127.0.0.1:8554/garage"},
		{in: "rtsp://127.0.0.1:18554/cam_1_main", reason: ReasonInternalPort},
		{in: "rtsp://localhost:18888/x", reason: ReasonInternalPort},
		{in: "rtsp://[::1]:18554/x", reason: ReasonInternalPort},
		{in: "rtsp://192.168.1.5:18554/x", want: "rtsp://192.168.1.5:18554/x"},
		{in: "http://192.168.1.64/stream", reason: ReasonScheme},
		{in: "192.168.1.64:554/stream", reason: ReasonScheme},
		{in: "rtsp:///stream", reason: ReasonHost},
		{in: "rtsp://192.168.1.64:99999/x", reason: ReasonHost},
		{in: "rtsp://192.168.1.64/a b", reason: ReasonCharacters},
		{in: "rtsp://192.168.1.64/a\x00b", reason: ReasonCharacters},
		{in: "rtsp://192.168.1.64/a#frag", reason: ReasonFragment},
		{in: "rtsp://192.168.1.64/" + strings.Repeat("a", maxURLLen), reason: ReasonTooLong},
	} {
		s, user, pass, err := v.Parse("mainUrl", tc.in)
		if tc.reason != "" {
			if reason(err) != tc.reason {
				t.Errorf("%q: err %v, want reason %s", tc.in, err, tc.reason)
			}
			continue
		}
		if err != nil || s.String() != tc.want || user != tc.user || pass != tc.pass {
			t.Errorf("%q: got %q user %q pass %q err %v; want %q", tc.in, s, user, pass, err, tc.want)
		}
	}
}

func TestWithCredentials(t *testing.T) {
	s := MustParse("rtsp://192.168.1.64:554/live?ch=1")
	if got := s.WithCredentials("admin", "p@ss/w:rd"); got != "rtsp://admin:p%40ss%2Fw%3Ard@192.168.1.64:554/live?ch=1" {
		t.Errorf("got %q", got)
	}
	if got := s.WithCredentials("", ""); got != "rtsp://192.168.1.64:554/live?ch=1" {
		t.Errorf("no credentials: %q", got)
	}
	// 原值不变
	if s.String() != "rtsp://192.168.1.64:554/live?ch=1" {
		t.Errorf("original changed: %q", s)
	}
	if (StreamURL{}).WithCredentials("a", "b") != "" {
		t.Error("zero URL")
	}
}

// FuzzParse：任意输入都不能让校验崩溃；通过校验的地址不含控制字符和空白、协议是 rtsp 或 rtsps、
// 不带账号密码，再解析一次结果不变（docs/04 §10）。
func FuzzParse(f *testing.F) {
	for _, s := range []string{
		"rtsp://admin:pass@192.168.1.64:554/Streaming/Channels/101",
		"rtsps://cam.local/live",
		"rtsp://[fe80::1%25eth0]/x",
		"rtsp://127.0.0.1:18554/cam_1_main",
		"rtsp://h/p?q=1#frag",
		"RTSP://U:P@H:99999/",
		"rtsp://a\nb/",
	} {
		f.Add(s)
	}
	v := Validator{InternalPorts: []int{18554}}
	f.Fuzz(func(t *testing.T, raw string) {
		s, _, _, err := v.Parse("url", raw)
		if err != nil {
			return
		}
		out := s.String()
		if strings.ContainsFunc(out, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) {
			t.Fatalf("accepted %q with control or space characters: %q", raw, out)
		}
		if !strings.HasPrefix(out, "rtsp://") && !strings.HasPrefix(out, "rtsps://") {
			t.Fatalf("accepted %q with scheme: %q", raw, out)
		}
		again, user, pass, err := v.Parse("url", out)
		if err != nil || again.String() != out || user != "" || pass != "" {
			t.Fatalf("not stable: %q -> %q -> %q (%v, user %q)", raw, out, again.String(), err, user)
		}
	})
}
