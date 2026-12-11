package engine

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bluenviron/gortsplib/v5"
	"github.com/bluenviron/gortsplib/v5/pkg/base"
	"github.com/bluenviron/gortsplib/v5/pkg/description"
	"github.com/bluenviron/gortsplib/v5/pkg/format"
	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h264"

	"easyeye/internal/db"
	"easyeye/internal/db/store"
	"easyeye/internal/motion"
	"easyeye/internal/mtx"
	"easyeye/internal/recording"
)

// 集成测试：启动真实的 MediaMTX，从进程内的 RTSP 服务器拉流并录像（docs/07 §5）。
// 需要 MediaMTX 可执行文件：EASYEYE_TEST_MEDIAMTX=/path/to/mediamtx go test ./internal/engine/ -run Integration
func TestIntegrationWithMediaMTX(t *testing.T) {
	bin := os.Getenv("EASYEYE_TEST_MEDIAMTX")
	if bin == "" {
		t.Skip("set EASYEYE_TEST_MEDIAMTX to the mediamtx binary")
	}
	src := startTestCamera(t)
	dir := t.TempDir()
	cams := &lockedCameras{list: []store.Camera{{
		ID: 1, Enabled: 1, RecordEnabled: 1, RecordAudio: 1, MainUrl: src, MotionEnabled: 1, MotionSensitivity: 5, MotionMasks: "[]",
		StreamInfo: `{"main":{"video":{"codec":"H264"}}}`, // 没有音频：直接拉流
	}, {
		// 连不上的摄像头：MediaMTX 一直重试拉流，状态必须是离线
		ID: 2, Enabled: 1, MainUrl: "rtsp://127.0.0.1:1/none", MotionMasks: "[]", StreamInfo: `{"main":{"video":{"codec":"H264"}}}`,
	}}}
	base, webrtc := freePorts(t)
	motionDB, err := db.Open(context.Background(), filepath.Join(dir, "easyeye.db"), testLog(t))
	if err != nil {
		t.Fatal(err)
	}
	defer motionDB.Close()
	if _, err := motionDB.Queries().CreateCamera(context.Background(), store.CreateCameraParams{Name: "c", MainUrl: src, RetentionDays: 7, MotionSensitivity: 5, StreamInfo: "{}"}); err != nil {
		t.Fatal(err)
	}
	// 截图和移动侦测需要 ffmpeg
	ffmpeg, ffErr := exec.LookPath(cmp.Or(os.Getenv("EASYEYE_TEST_FFMPEG"), "ffmpeg"))
	var rec *motion.Recorder
	if ffErr == nil {
		ffmpeg, _ = filepath.Abs(ffmpeg)
		rec = motion.NewRecorder(motionDB, testLog(t))
	}
	e, err := New(Options{
		MediaMTX: bin, FFmpeg: ffmpeg, Ports: mtx.PortsFromBase(base, webrtc), Motion: rec,
		RunDir: filepath.Join(dir, "run"), RecordingsDir: filepath.Join(dir, "rec"), Cameras: cams, Log: testLog(t), NoHooks: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := e.Start(ctx); err != nil {
		cancel()
		t.Fatal(err)
	}
	defer func() { cancel(); e.Wait() }()

	// 生成的配置文件包含摄像头地址，权限必须是 0600
	if st, err := os.Stat(filepath.Join(dir, "run", "mediamtx.yml")); err != nil || (st.Mode().Perm()&0o077 != 0 && runtimeIsUnix()) {
		t.Fatalf("config file: %v %v", st.Mode(), err)
	}

	waitFor(t, 20*time.Second, "camera online, recording, file written", func() bool {
		e.collect(ctx)
		st, _ := e.CameraStatus(1)
		files, _ := filepath.Glob(filepath.Join(dir, "rec", "cam_1_main", "*", "*.mp4"))
		return st.Online && st.Recording && len(files) > 0
	})
	if st, ok := e.CameraStatus(2); !ok || st.Online {
		t.Fatalf("unreachable camera reported online: %+v %v", st, ok)
	}

	// 录像索引能增量解析 MediaMTX 正在写入的文件（docs/03 §4.2）：测试流每秒一个关键帧
	waitFor(t, 20*time.Second, "recording long enough for a cut point", func() bool {
		files, _ := filepath.Glob(filepath.Join(dir, "rec", "cam_1_main", "*", "*.mp4"))
		if len(files) == 0 {
			return false
		}
		rel, _ := filepath.Rel(filepath.Join(dir, "rec"), files[0])
		if _, _, err := recording.ParseName(filepath.ToSlash(rel)); err != nil {
			t.Fatalf("recording file name: %v", err)
		}
		var sc recording.Scanner
		if err := sc.ScanFile(files[0]); err != nil {
			t.Fatalf("scan recording: %v", err)
		}
		f := sc.File()
		return f.InitEnd > 0 && len(recording.CutPoints(f, recording.MinCut)) >= 2
	})

	// 控制 API 必须鉴权：不带凭据访问被拒绝
	anon := newAPIClient(e.o.Ports.API, mtx.Credential{User: "nobody", Pass: "wrong"})
	if err := anon.ping(ctx); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("anonymous control API access: %v", err)
	}

	// LL-HLS 经代理拿到播放列表：第一次请求的 cookieCheck 跳转被改写回客户端路径
	hlsRec := httptest.NewRecorder()
	hlsReq := httptest.NewRequest(http.MethodGet, "/api/v1/media/cameras/1/main/hls/index.m3u8", nil)
	e.Proxy().HLS(hlsRec, hlsReq, MainPath(1), "index.m3u8")
	if loc := hlsRec.Header().Get("Location"); hlsRec.Code == http.StatusFound && strings.HasPrefix(loc, "/api/v1/media/cameras/1/main/hls/index.m3u8?") {
		u, _ := url.Parse(loc)
		hlsRec = httptest.NewRecorder()
		hlsReq = httptest.NewRequest(http.MethodGet, loc, nil)
		e.Proxy().HLS(hlsRec, hlsReq, MainPath(1), strings.TrimPrefix(u.Path, "/api/v1/media/cameras/1/main/hls/"))
	}
	if hlsRec.Code != http.StatusOK || !strings.HasPrefix(hlsRec.Body.String(), "#EXTM3U") {
		t.Fatalf("hls: %d %v %q", hlsRec.Code, hlsRec.Header(), hlsRec.Body)
	}

	if ffErr == nil {
		// 移动侦测：没有子码流，只解码主码流的关键帧（测试流每秒一个）。侦测不计入观看人数
		waitFor(t, 20*time.Second, "motion decoder receiving keyframes", func() bool {
			e.mu.Lock()
			m, ok := e.motions[1]
			e.mu.Unlock()
			return ok && m.conf.keyOnly && m.worker.frames.Load() >= 2
		})
		// 前面的 LL-HLS 请求在 MediaMTX 中留下一个读者，所以比较读者数而不是看是否为 0
		e.collect(ctx)
		items, _ := e.api.paths(ctx)
		st, _ := e.CameraStatus(1)
		for _, p := range items {
			if p.Name == MainPath(1) && st.Viewers != p.ReaderCount-1 {
				t.Fatalf("motion detection counted as a viewer: %d readers, %d viewers", p.ReaderCount, st.Viewers)
			}
		}
		jpeg, err := e.Snapshot(ctx, 1, false)
		if err != nil || len(jpeg) < 100 || jpeg[0] != 0xff || jpeg[1] != 0xd8 {
			t.Fatalf("snapshot: %d bytes, %v", len(jpeg), err)
		}
		again, err := e.Snapshot(ctx, 1, false)
		if err != nil || &again[0] != &jpeg[0] {
			t.Fatalf("second snapshot should come from the cache: %v", err)
		}
		if _, err := e.Snapshot(ctx, 2, true); !errors.Is(err, ErrStreamUnavailable) {
			t.Fatalf("unreachable camera snapshot: %v", err)
		}
	} else {
		t.Log("ffmpeg not found; snapshot not tested")
	}

	// 停用后路径被删除
	cams.set(func(l []store.Camera) { l[0].Enabled = 0 })
	if err := e.reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	paths, err := e.api.configPaths(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := paths[MainPath(1)]; ok {
		t.Fatal("disabled camera still has a path")
	}
}

func runtimeIsUnix() bool { return os.PathSeparator == '/' }

type lockedCameras struct {
	mu   sync.Mutex
	list []store.Camera
}

func (c *lockedCameras) List(context.Context) ([]store.Camera, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]store.Camera(nil), c.list...), nil
}

func (c *lockedCameras) Credentials(cam store.Camera) (string, string, error) { return "", "", nil }

func (c *lockedCameras) set(f func([]store.Camera)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f(c.list)
}

func waitFor(t *testing.T, limit time.Duration, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// freePorts 找一组空闲的内部端口基准值和 WebRTC 端口。
func freePorts(t *testing.T) (int, int) {
	t.Helper()
	free := func(port int) bool {
		l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			return false
		}
		l.Close()
		u, err := net.ListenPacket("udp", fmt.Sprintf(":%d", port))
		if err != nil {
			return false
		}
		u.Close()
		return true
	}
	for range 50 {
		base := 20000 + rand.IntN(8000) //nolint:gosec // 测试中选端口
		p := mtx.PortsFromBase(base, base+100)
		all := append(p.LoopbackOnly(), p.WebRTCMedia)
		ok := true
		for _, port := range all {
			if !free(port) {
				ok = false
				break
			}
		}
		if ok {
			return base, base + 100
		}
	}
	t.Fatal("no free ports")
	return 0, 0
}

// loadTestAUs 读取 testdata/160x90.h264：ffmpeg 用 testsrc2 生成的 2 秒、25 fps、关键帧间隔 1 秒的 H.264
// （Baseline，带 AUD 分隔）。MediaMTX 录像时会解析 slice，所以必须是真实的码流：
//
//	ffmpeg -f lavfi -i testsrc2=size=160x90:rate=25 -frames:v 50 -c:v libx264 -preset ultrafast -profile:v baseline \
//	  -crf 45 -g 25 -bf 0 -x264-params aud=1:repeat-headers=1 -pix_fmt yuv420p -f h264 testdata/160x90.h264
func loadTestAUs(t *testing.T) (aus [][][]byte, sps, pps []byte) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "160x90.h264"))
	if err != nil {
		t.Fatal(err)
	}
	// h264.AnnexB.Unmarshal 限制单个访问单元的 NALU 数量，这里是整个文件，自己按起始码切分
	for _, n := range splitAnnexB(raw) {
		switch h264.NALUType(n[0] & 0x1f) {
		case h264.NALUTypeAccessUnitDelimiter:
			aus = append(aus, nil)
			continue
		case h264.NALUTypeSPS:
			sps = n
		case h264.NALUTypePPS:
			pps = n
		}
		if len(aus) > 0 {
			aus[len(aus)-1] = append(aus[len(aus)-1], n)
		}
	}
	if len(aus) != 50 || sps == nil || pps == nil {
		t.Fatalf("testdata: %d access units, sps %v, pps %v", len(aus), sps != nil, pps != nil)
	}
	return aus, sps, pps
}

// splitAnnexB 按起始码 00 00 01（或 00 00 00 01）切分 NALU。
func splitAnnexB(b []byte) [][]byte {
	var out [][]byte
	start := -1
	for i := 0; i+3 <= len(b); {
		if b[i] == 0 && b[i+1] == 0 && b[i+2] == 1 {
			if start >= 0 {
				out = append(out, bytes.TrimRight(b[start:i], "\x00"))
			}
			i += 3
			start = i
			continue
		}
		i++
	}
	if start >= 0 && start < len(b) {
		out = append(out, b[start:])
	}
	return out
}

type testCamera struct {
	server *gortsplib.Server
	stream *gortsplib.ServerStream
}

func (c *testCamera) OnDescribe(*gortsplib.ServerHandlerOnDescribeCtx) (*base.Response, *gortsplib.ServerStream, error) {
	return &base.Response{StatusCode: base.StatusOK}, c.stream, nil
}

func (c *testCamera) OnSetup(*gortsplib.ServerHandlerOnSetupCtx) (*base.Response, *gortsplib.ServerStream, error) {
	return &base.Response{StatusCode: base.StatusOK}, c.stream, nil
}

func (c *testCamera) OnPlay(*gortsplib.ServerHandlerOnPlayCtx) (*base.Response, error) {
	return &base.Response{StatusCode: base.StatusOK}, nil
}

// startTestCamera 启动一个进程内的 RTSP 服务器，按 25 fps 实时循环发送 testdata 中的 H.264。
func startTestCamera(t *testing.T) string {
	t.Helper()
	aus, sps, pps := loadTestAUs(t)
	forma := &format.H264{PayloadTyp: 96, PacketizationMode: 1, SPS: sps, PPS: pps}
	desc := &description.Session{Medias: []*description.Media{{Type: description.MediaTypeVideo, Formats: []format.Format{forma}}}}
	c := &testCamera{}
	var addr string
	c.server = &gortsplib.Server{
		Handler: c, RTSPAddress: "127.0.0.1:0",
		Listen: func(network, _ string) (net.Listener, error) {
			l, err := net.Listen(network, "127.0.0.1:0")
			if err == nil {
				addr = l.Addr().String()
			}
			return l, err
		},
	}
	if err := c.server.Start(); err != nil {
		t.Fatal(err)
	}
	c.stream = &gortsplib.ServerStream{Server: c.server, Desc: desc}
	if err := c.stream.Initialize(); err != nil {
		t.Fatal(err)
	}
	enc, err := forma.CreateEncoder()
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(40 * time.Millisecond)
		defer tick.Stop()
		for n := uint32(0); ; n++ {
			select {
			case <-stop:
				return
			case <-tick.C:
			}
			pkts, err := enc.Encode(aus[int(n)%len(aus)])
			if err != nil {
				return
			}
			for _, p := range pkts {
				p.Timestamp += n * 3600
				_ = c.stream.WritePacketRTP(desc.Medias[0], p)
			}
		}
	}()
	t.Cleanup(func() {
		close(stop)
		<-done
		c.stream.Close()
		c.server.Close()
	})
	return "rtsp://" + addr + "/stream1"
}

// testLog 在 go test -v 时输出日志，便于排查 MediaMTX 的问题
func testLog(t *testing.T) *slog.Logger {
	if !testing.Verbose() {
		return quiet
	}
	return slog.New(slog.NewTextHandler(tWriter{t}, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

type tWriter struct{ t *testing.T }

func (w tWriter) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimRight(string(p), "\n"))
	return len(p), nil
}
