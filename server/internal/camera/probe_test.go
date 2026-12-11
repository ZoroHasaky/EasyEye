package camera

import (
	"context"
	"errors"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bluenviron/gortsplib/v5"
	"github.com/bluenviron/gortsplib/v5/pkg/base"
	"github.com/bluenviron/gortsplib/v5/pkg/description"
	"github.com/bluenviron/gortsplib/v5/pkg/format"
	"github.com/bluenviron/gortsplib/v5/pkg/liberrors"

	"easyeye/internal/apierr"
)

// 1920×1080、25 fps 的 H.264 High Profile SPS（取自 mediacommon 的测试数据）
var (
	testSPS = []byte{
		0x67, 0x64, 0x00, 0x29, 0xac, 0x13, 0x31, 0x40, 0x78, 0x04, 0x47, 0xde, 0x03, 0xea, 0x02, 0x02,
		0x03, 0xe0, 0x00, 0x00, 0x03, 0x00, 0x20, 0x00, 0x00, 0x06, 0x52,
	}
	testPPS = []byte{0x68, 0xee, 0x3c, 0x80}
)

type testCamera struct {
	user, pass string
	path       string
	desc       *description.Session
	// gop 是关键帧间隔（帧数），bframes 为 true 时按 I P B B 的顺序发送
	gop     int
	bframes bool

	server *gortsplib.Server
	stream *gortsplib.ServerStream
	addr   string
	stop   chan struct{}
	wg     sync.WaitGroup
}

func (tc *testCamera) OnDescribe(ctx *gortsplib.ServerHandlerOnDescribeCtx) (*base.Response, *gortsplib.ServerStream, error) {
	if tc.user != "" && !ctx.Conn.VerifyCredentials(ctx.Request, tc.user, tc.pass) {
		return &base.Response{StatusCode: base.StatusUnauthorized}, nil, liberrors.ErrServerAuth{}
	}
	if strings.TrimPrefix(ctx.Path, "/") != tc.path {
		return &base.Response{StatusCode: base.StatusNotFound}, nil, nil
	}
	return &base.Response{StatusCode: base.StatusOK}, tc.stream, nil
}

func (tc *testCamera) OnSetup(ctx *gortsplib.ServerHandlerOnSetupCtx) (*base.Response, *gortsplib.ServerStream, error) {
	if tc.user != "" && !ctx.Conn.VerifyCredentials(ctx.Request, tc.user, tc.pass) {
		return &base.Response{StatusCode: base.StatusUnauthorized}, nil, liberrors.ErrServerAuth{}
	}
	return &base.Response{StatusCode: base.StatusOK}, tc.stream, nil
}

func (tc *testCamera) OnPlay(*gortsplib.ServerHandlerOnPlayCtx) (*base.Response, error) {
	return &base.Response{StatusCode: base.StatusOK}, nil
}

func h264Desc(withAudio bool) *description.Session {
	d := &description.Session{Medias: []*description.Media{{
		Type:    description.MediaTypeVideo,
		Formats: []format.Format{&format.H264{PayloadTyp: 96, PacketizationMode: 1, SPS: testSPS, PPS: testPPS}},
	}}}
	if withAudio {
		d.Medias = append(d.Medias, &description.Media{
			Type:    description.MediaTypeAudio,
			Formats: []format.Format{&format.G711{PayloadTyp: 8, SampleRate: 8000, ChannelCount: 1}},
		})
	}
	return d
}

func startCamera(t *testing.T, tc *testCamera) string {
	t.Helper()
	if tc.path == "" {
		tc.path = "stream1"
	}
	tc.server = &gortsplib.Server{
		Handler:     tc,
		RTSPAddress: "127.0.0.1:0",
		Listen: func(network, _ string) (net.Listener, error) {
			l, err := net.Listen(network, "127.0.0.1:0")
			if err == nil {
				tc.addr = l.Addr().String()
			}
			return l, err
		},
	}
	if err := tc.server.Start(); err != nil {
		t.Fatal(err)
	}
	tc.stream = &gortsplib.ServerStream{Server: tc.server, Desc: tc.desc}
	if err := tc.stream.Initialize(); err != nil {
		t.Fatal(err)
	}
	tc.stop = make(chan struct{})
	if forma, ok := tc.desc.Medias[0].Formats[0].(*format.H264); ok {
		tc.wg.Add(1)
		go tc.writeVideo(t, forma)
	}
	t.Cleanup(func() {
		close(tc.stop)
		tc.wg.Wait()
		tc.stream.Close()
		tc.server.Close()
	})
	return "rtsp://" + tc.addr + "/" + tc.path
}

// writeVideo 按 25 fps 的时间戳循环发送帧。发送速度比实时快，测试不用等。
func (tc *testCamera) writeVideo(t *testing.T, forma *format.H264) {
	defer tc.wg.Done()
	enc, err := forma.CreateEncoder()
	if err != nil {
		t.Error(err)
		return
	}
	const frameTicks = 90000 / 25
	// B 帧时的显示顺序偏移：解码顺序 I P B B P B B …，对应显示顺序 0 3 1 2 6 4 5 …
	reorder := []int64{0, 2, -1, -1}
	medi := tc.desc.Medias[0]
	tick := time.NewTicker(2 * time.Millisecond)
	defer tick.Stop()
	for n := int64(0); ; n++ {
		select {
		case <-tc.stop:
			return
		case <-tick.C:
		}
		pos := n % int64(tc.gop)
		au := [][]byte{{0x41, 0x9a, 0x02, 0x03}}
		if pos == 0 {
			au = [][]byte{testSPS, testPPS, {0x65, 0x88, 0x84, 0x00}}
		}
		pts := n
		if tc.bframes && pos != 0 {
			pts = n + reorder[pos%4]
		}
		pkts, err := enc.Encode(au)
		if err != nil {
			t.Error(err)
			return
		}
		for _, p := range pkts {
			p.Timestamp += uint32(pts * frameTicks)
			_ = tc.stream.WritePacketRTP(medi, p)
		}
	}
}

func code(err error) string {
	var e *apierr.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func TestProbeH264(t *testing.T) {
	url := startCamera(t, &testCamera{desc: h264Desc(true), gop: 50})
	info, err := Probe(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	v := info.Video
	if v == nil || v.Codec != "H264" || v.Width != 1920 || v.Height != 1080 || v.FPS != 25 ||
		v.KeyframeInterval != 2 || v.KeyframeIntervalIsMin || v.BFrames {
		t.Fatalf("video %+v", v)
	}
	if a := info.Audio; a == nil || a.Codec != "G711A" || a.SampleRate != 8000 || a.Channels != 1 {
		t.Fatalf("audio %+v", a)
	}
	if h := Hints(&info, nil); len(h) != 0 {
		t.Fatalf("hints %v", h)
	}
}

func TestProbeBFramesAndLongGOP(t *testing.T) {
	url := startCamera(t, &testCamera{desc: h264Desc(false), gop: 200, bframes: true})
	info, err := Probe(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	if v := info.Video; v == nil || !v.BFrames || v.KeyframeInterval != 8 || info.Audio != nil {
		t.Fatalf("info %+v %+v", v, info.Audio)
	}
	h := Hints(&info, nil)
	if !strings.Contains(strings.Join(toStrings(h), ","), "keyframe_interval_long,b_frames") {
		t.Fatalf("hints %v", h)
	}
}

func toStrings(h []Hint) []string {
	out := make([]string, len(h))
	for i, x := range h {
		out[i] = string(x)
	}
	return out
}

func TestProbeAuth(t *testing.T) {
	url := startCamera(t, &testCamera{desc: h264Desc(false), gop: 25, user: "admin", pass: "p@ss word"})
	if _, err := Probe(context.Background(), url); code(err) != "camera_unauthorized" {
		t.Fatalf("no credentials: %v", err)
	}
	s := MustParse(url)
	if _, err := Probe(context.Background(), s.WithCredentials("admin", "wrong")); code(err) != "camera_unauthorized" {
		t.Fatalf("wrong password: %v", err)
	}
	if info, err := Probe(context.Background(), s.WithCredentials("admin", "p@ss word")); err != nil || info.Video == nil {
		t.Fatalf("right password: %+v %v", info, err)
	}
}

func TestProbeErrors(t *testing.T) {
	url := startCamera(t, &testCamera{desc: h264Desc(false), gop: 25})
	if _, err := Probe(context.Background(), strings.Replace(url, "stream1", "nope", 1)); code(err) != "camera_path_not_found" {
		t.Errorf("wrong path: %v", err)
	}

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedAddr := l.Addr().String()
	l.Close()
	if _, err := Probe(context.Background(), "rtsp://"+closedAddr+"/x"); code(err) != "camera_unreachable" {
		t.Errorf("closed port: %v", err)
	}

	audioOnly := &description.Session{Medias: []*description.Media{{
		Type:    description.MediaTypeAudio,
		Formats: []format.Format{&format.G711{PayloadTyp: 0, MULaw: true, SampleRate: 8000, ChannelCount: 1}},
	}}}
	url2 := startCamera(t, &testCamera{desc: audioOnly})
	info, err := Probe(context.Background(), url2)
	if code(err) != "camera_no_video" || info.Audio == nil || info.Audio.Codec != "G711U" {
		t.Errorf("audio only: %+v %v", info, err)
	}

	// 摄像头收到请求后直接断开（M1-S3 中 TP-Link 主码流已被占用时的表现）
	hangup, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer hangup.Close()
	go func() {
		for {
			c, err := hangup.Accept()
			if err != nil {
				return
			}
			buf := make([]byte, 1024)
			_, _ = c.Read(buf)
			c.Close()
		}
	}()
	if _, err := Probe(context.Background(), "rtsp://"+hangup.Addr().String()+"/stream1"); code(err) != "camera_connection_closed" {
		t.Errorf("hang up: %v", err)
	}

	// 有视频轨但一直没有数据
	silent := &testCamera{desc: &description.Session{Medias: []*description.Media{{
		Type:    description.MediaTypeVideo,
		Formats: []format.Format{&format.H265{PayloadTyp: 96}},
	}}}}
	url3 := startCamera(t, silent)
	start := time.Now()
	if _, err := probe(context.Background(), url3, 500*time.Millisecond); code(err) != "camera_no_data" {
		t.Errorf("silent camera: %v", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("probe did not respect its time limit: %v", time.Since(start))
	}
}

func TestHints(t *testing.T) {
	h265 := &StreamInfo{Video: &VideoInfo{Codec: "H265", Width: 2560, Height: 1440, KeyframeInterval: 2}}
	subBig := &StreamInfo{Video: &VideoInfo{Codec: "H265", Width: 1920, Height: 1080, KeyframeInterval: 2}}
	subOK := &StreamInfo{Video: &VideoInfo{Codec: "H264", Width: 640, Height: 360, KeyframeInterval: 2}}
	if got := toStrings(Hints(h265, subBig)); strings.Join(got, ",") != "no_h264,sub_resolution_high" {
		t.Errorf("h265 both: %v", got)
	}
	if got := Hints(h265, subOK); len(got) != 0 {
		t.Errorf("h264 sub: %v", got)
	}
	if got := toStrings(Hints(h265, nil)); strings.Join(got, ",") != "no_h264" {
		t.Errorf("h265 only: %v", got)
	}
}

// 连接真实摄像头或虚拟摄像头：EASYEYE_PROBE_URLS="rtsp://user:pass@host/path,..." go test -run TestProbeLive -v
func TestProbeLive(t *testing.T) {
	urls := os.Getenv("EASYEYE_PROBE_URLS")
	if urls == "" {
		t.Skip("set EASYEYE_PROBE_URLS to probe real cameras")
	}
	for _, u := range strings.Split(urls, ",") {
		start := time.Now()
		info, err := Probe(context.Background(), u)
		redacted := MustParse(u).String()
		if err != nil {
			t.Logf("%s: %v (%v)", redacted, err, time.Since(start).Round(time.Millisecond))
			continue
		}
		t.Logf("%s: video %+v audio %+v hints %v (%v)", redacted, *info.Video, info.Audio, Hints(&info, nil), time.Since(start).Round(time.Millisecond))
	}
}
