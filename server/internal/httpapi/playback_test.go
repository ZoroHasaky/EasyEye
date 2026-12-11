package httpapi

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Eyevinn/mp4ff/mp4"

	"easyeye/internal/recording"
)

// 用 recording 包的真实 fMP4 搭两个首尾相接的录像文件，经录像索引走完整个回放流程（docs/03 §5）。
func TestPlaybackFlow(t *testing.T) {
	ts := newTestServer(t)
	ts.setup(t)
	admin := ts.bearer(t, "admin")
	if rec := ts.do(t, req{method: http.MethodPost, path: "/api/v1/cameras", header: admin,
		body: CameraInput{Name: ptr("门口"), MainUrl: ptr("rtsp://192.168.1.64/stream1")}}); rec.Code != http.StatusCreated {
		t.Fatalf("create camera: %d %s", rec.Code, rec.Body)
	}
	data, err := os.ReadFile("../recording/testdata/10s.mp4")
	if err != nil {
		t.Fatal(err)
	}
	root := ts.s.recordingsDir
	names := []string{
		"cam_1_main/2026-12-11/10-00-00-000000_+0800.mp4",
		"cam_1_main/2026-12-11/10-00-10-000000_+0800.mp4",
		"cam_1_main/2026-12-11/10-05-00-000000_+0800.mp4", // 5 分钟之后：另一个窗口
	}
	for _, n := range names {
		p := filepath.Join(root, filepath.FromSlash(n))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := recording.NewIndexer(ts.s.db, root, quiet).Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}

	get := func(path string) *testResp {
		rec := ts.do(t, req{method: http.MethodGet, path: path, header: admin})
		return &testResp{rec.Code, rec.Body.Bytes(), rec.Header()}
	}
	rec := ts.do(t, req{method: http.MethodGet, header: admin, path: "/api/v1/cameras/1/playback?at=2026-12-11T10:00:05%2B08:00"})
	if rec.Code != http.StatusOK {
		t.Fatalf("playback: %d %s", rec.Code, rec.Body)
	}
	pw := decode[PlaybackWindow](t, rec)
	cst := time.FixedZone("", 8*3600)
	if !pw.WindowStart.Equal(time.Date(2026, 12, 11, 10, 0, 0, 0, cst)) || pw.Live || pw.Offset < 4.9 || pw.Offset > 5.1 ||
		pw.WindowEnd.Sub(pw.WindowStart) < 19*time.Second || pw.WindowEnd.Sub(pw.WindowStart) > 21*time.Second {
		t.Fatalf("window %+v", pw)
	}
	pl := get(pw.Playlist)
	body := string(pl.body)
	if pl.status != http.StatusOK || !strings.Contains(body, "#EXT-X-ENDLIST") || strings.Count(body, "#EXT-X-PROGRAM-DATE-TIME") != 2 {
		t.Fatalf("playlist %d:\n%s", pl.status, body)
	}
	base := strings.TrimSuffix(pw.Playlist, "index.m3u8")
	init := get(base + "init.mp4")
	if init.status != http.StatusOK || !bytes.Contains(init.body[:16], []byte("ftyp")) {
		t.Fatalf("init %d", init.status)
	}
	var segs int
	for _, line := range strings.Split(body, "\n") {
		if !strings.HasPrefix(line, "seg/") {
			continue
		}
		r := get(base + line)
		if r.status != http.StatusOK || r.header.Get("Cache-Control") != "private, max-age=86400" {
			t.Fatalf("%s: %d %v", line, r.status, r.header)
		}
		if _, err := mp4.DecodeFile(bytes.NewReader(r.body)); err != nil {
			t.Fatalf("%s does not decode: %v", line, err)
		}
		segs++
	}
	if segs != 6 {
		t.Fatalf("%d segments, want 6 (3 per file)", segs)
	}

	// 窗口从包含 at 的文件开始
	rec = ts.do(t, req{method: http.MethodGet, header: admin, path: "/api/v1/cameras/1/playback?at=2026-12-11T10:00:15%2B08:00"})
	if pw := decode[PlaybackWindow](t, rec); rec.Code != http.StatusOK || pw.WindowStart.Second() != 10 || pw.Offset < 4.9 || pw.Offset > 5.1 {
		t.Fatalf("second file: %d %+v", rec.Code, pw)
	}

	// 播完后以 windowEnd 请求：得到下一段，不是同一个窗口
	rec = ts.do(t, req{method: http.MethodGet, header: admin, path: "/api/v1/cameras/1/playback?at=" +
		strings.ReplaceAll(pw.WindowEnd.Format(time.RFC3339Nano), "+", "%2B")})
	if next := decode[PlaybackWindow](t, rec); rec.Code != http.StatusOK || next.Playlist == pw.Playlist || next.WindowStart.Minute() != 5 {
		t.Fatalf("at windowEnd: %d %+v", rec.Code, next)
	}

	// 落在空隙里：forward 取之后的一段，backward 取之前的一段
	rec = ts.do(t, req{method: http.MethodGet, header: admin, path: "/api/v1/cameras/1/playback?at=2026-12-11T10:02:00%2B08:00"})
	if pw := decode[PlaybackWindow](t, rec); rec.Code != http.StatusOK || pw.WindowStart.Minute() != 5 || pw.Offset != 0 {
		t.Fatalf("forward: %d %+v", rec.Code, pw)
	}
	rec = ts.do(t, req{method: http.MethodGet, header: admin, path: "/api/v1/cameras/1/playback?at=2026-12-11T10:02:00%2B08:00&direction=backward"})
	if pw := decode[PlaybackWindow](t, rec); rec.Code != http.StatusOK || pw.WindowStart.Minute() != 0 {
		t.Fatalf("backward: %d %+v", rec.Code, pw)
	}
	rec = ts.do(t, req{method: http.MethodGet, header: admin, path: "/api/v1/cameras/1/playback?at=2026-12-11T11:00:00%2B08:00"})
	if rec.Code != http.StatusNotFound || errorCode(t, rec) != "no_recording" {
		t.Fatalf("after last: %d %s", rec.Code, rec.Body)
	}

	// 地址被篡改：窗口或分片不存在
	for _, p := range []string{
		strings.Replace(pw.Playlist, "/vod/", "/vod/x", 1),
		"/api/v1/media/cameras/1/vod/99-99/index.m3u8",
		base + "seg/99/0.m4s",
		base + "seg/1/9.m4s",
		base + "../../etc/passwd",
	} {
		if r := get(p); r.status != http.StatusNotFound && r.status != http.StatusBadRequest {
			t.Errorf("%s: %d", p, r.status)
		}
	}
	// 录像已被清理
	if err := os.Remove(filepath.Join(root, filepath.FromSlash(names[0]))); err != nil {
		t.Fatal(err)
	}
	if r := get(base + "init.mp4"); r.status != http.StatusNotFound {
		t.Errorf("removed file: %d", r.status)
	}
}

type testResp struct {
	status int
	body   []byte
	header http.Header
}
