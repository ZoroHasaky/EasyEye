package camera

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/bluenviron/gortsplib/v5"
	"github.com/bluenviron/gortsplib/v5/pkg/base"
	"github.com/bluenviron/gortsplib/v5/pkg/description"
	"github.com/bluenviron/gortsplib/v5/pkg/format"
	"github.com/bluenviron/gortsplib/v5/pkg/format/rtph264"
	"github.com/bluenviron/gortsplib/v5/pkg/format/rtph265"
	"github.com/bluenviron/gortsplib/v5/pkg/liberrors"
	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h264"
	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h265"
	"github.com/pion/rtp"

	"easyeye/internal/apierr"
)

const (
	// 连接测试最多读取 10 秒或 2 个关键帧（docs/03 §3.2）
	probeLimit     = 10 * time.Second
	probeIOTimeout = 5 * time.Second
)

// StreamInfo 是连接测试读到的码流信息，保存在 cameras.stream_info 中。
type StreamInfo struct {
	Video *VideoInfo `json:"video,omitempty"`
	Audio *AudioInfo `json:"audio,omitempty"`
}

type VideoInfo struct {
	Codec  string  `json:"codec"` // H264、H265
	Width  int     `json:"width"`
	Height int     `json:"height"`
	FPS    float64 `json:"fps"` // 0 表示读不出
	// KeyframeInterval 是关键帧间隔（秒）。KeyframeIntervalIsMin 为 true 时，测试期间只收到一个关键帧，
	// 实际间隔至少是这个值
	KeyframeInterval      float64 `json:"keyframeInterval"`
	KeyframeIntervalIsMin bool    `json:"keyframeIntervalIsMin,omitempty"`
	BFrames               bool    `json:"bFrames"`
}

type AudioInfo struct {
	Codec      string `json:"codec"` // AAC、G711A、G711U、Opus、LPCM、MP3，或 gortsplib 给出的编码名
	SampleRate int    `json:"sampleRate"`
	Channels   int    `json:"channels"`
}

// 连接测试的错误码。在接口中作为单个码流的结果返回，不是整个请求的错误（docs/03 §3.2）。
var (
	ErrCameraUnauthorized = apierr.New(http.StatusBadGateway, "camera_unauthorized", "camera rejected the username or password")
	ErrCameraNotFound     = apierr.New(http.StatusBadGateway, "camera_path_not_found", "camera has no stream at this path")
	ErrCameraUnreachable  = apierr.New(http.StatusBadGateway, "camera_unreachable", "camera address or port is unreachable")
	ErrCameraNoData       = apierr.New(http.StatusBadGateway, "camera_no_data", "connected, but no keyframe arrived within 10 seconds")
	// 摄像头收到请求后直接断开连接。M1-S3 实测：TP-Link 摄像头的主码流已经被其他客户端拉取时，
	// 第二个连接会被直接断开，账号密码错误时也一样，所以这里无法区分是连接数满了还是其他原因
	ErrCameraClosed = apierr.New(http.StatusBadGateway, "camera_connection_closed", "camera closed the connection; it may allow only a limited number of clients")
)

func errNoVideo(codecs []string) error {
	return apierr.New(http.StatusBadGateway, "camera_no_video", "no H.264 or H.265 video track").
		WithDetails(map[string]any{"codecs": codecs})
}

func errProtocol(err error) error {
	e := apierr.New(http.StatusBadGateway, "camera_protocol_error", "RTSP error: "+err.Error())
	e.Err = err
	return e
}

// Probe 用 gortsplib 在进程内连接摄像头，读取编码、分辨率、帧率、关键帧间隔、是否有 B 帧和音频编码。
// rawURL 带账号密码。只读视频轨，通过 TCP 传输。
func Probe(ctx context.Context, rawURL string) (StreamInfo, error) {
	return probe(ctx, rawURL, probeLimit)
}

func probe(ctx context.Context, rawURL string, limit time.Duration) (StreamInfo, error) {
	u, err := base.ParseURL(rawURL)
	if err != nil {
		return StreamInfo{}, errProtocol(err)
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()

	tcp := gortsplib.ProtocolTCP
	c := &gortsplib.Client{
		Scheme:       u.Scheme,
		Host:         u.Host,
		Protocol:     &tcp,
		ReadTimeout:  probeIOTimeout,
		WriteTimeout: probeIOTimeout,
		UserAgent:    "EasyEye",
		// 摄像头的 rtsps 证书几乎都是自签名的，无法校验
		TLSConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // #nosec G402 -- 同上
	}
	if err := c.Start(); err != nil {
		return StreamInfo{}, errProtocol(err)
	}
	defer c.Close()
	// 超时后关闭连接，正在等待的请求随之返回。Close 可以重复调用
	stop := context.AfterFunc(ctx, c.Close)
	defer stop()

	desc, _, err := c.Describe(u)
	if err != nil {
		return StreamInfo{}, mapError(err)
	}
	info := StreamInfo{Audio: findAudio(desc)}
	medi, forma, others := findVideo(desc)
	if medi == nil {
		return info, errNoVideo(others)
	}
	a, err := newAnalyzer(forma)
	if err != nil {
		return info, errProtocol(err)
	}
	if _, err := c.Setup(desc.BaseURL, medi, 0, 0); err != nil {
		return info, mapError(err)
	}
	done := make(chan struct{})
	var once sync.Once
	c.OnPacketRTP(medi, forma, func(pkt *rtp.Packet) {
		pts, ok := c.PacketPTS(medi, pkt)
		if ok && a.feed(pkt, pts) {
			once.Do(func() { close(done) })
		}
	})
	if _, err := c.Play(nil); err != nil {
		return info, mapError(err)
	}

	closed := make(chan error, 1)
	go func() { closed <- c.Wait() }()
	var connErr error
	select {
	case <-done:
	case <-ctx.Done():
	case connErr = <-closed:
	}
	c.Close()

	v, ok := a.result()
	if !ok {
		if connErr != nil && ctx.Err() == nil {
			return info, mapError(connErr)
		}
		return info, ErrCameraNoData
	}
	info.Video = &v
	return info, nil
}

func mapError(err error) error {
	var bad liberrors.ErrClientBadStatusCode
	if errors.As(err, &bad) {
		switch bad.Code {
		case base.StatusUnauthorized:
			return ErrCameraUnauthorized
		case base.StatusNotFound:
			return ErrCameraNotFound
		}
		return apierr.New(http.StatusBadGateway, "camera_rtsp_error", "camera returned "+bad.Message).
			WithDetails(map[string]any{"status": int(bad.Code)})
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET) {
		return ErrCameraClosed
	}
	var netErr net.Error
	if errors.As(err, &netErr) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return ErrCameraUnreachable
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		return ErrCameraUnreachable
	}
	return errProtocol(err)
}

func findVideo(desc *description.Session) (*description.Media, format.Format, []string) {
	var others []string
	for _, m := range desc.Medias {
		if m.Type != description.MediaTypeVideo || m.IsBackChannel {
			continue
		}
		for _, f := range m.Formats {
			switch f.(type) {
			case *format.H264, *format.H265:
				return m, f, nil
			}
			others = append(others, f.Codec())
		}
	}
	return nil, nil, others
}

func findAudio(desc *description.Session) *AudioInfo {
	for _, m := range desc.Medias {
		if m.Type != description.MediaTypeAudio || m.IsBackChannel {
			continue
		}
		for _, f := range m.Formats {
			switch f := f.(type) {
			case *format.MPEG4Audio:
				a := &AudioInfo{Codec: "AAC"}
				if f.Config != nil {
					a.SampleRate, a.Channels = f.Config.SampleRate, f.Config.ChannelCount
				}
				return a
			case *format.G711:
				codec := "G711A"
				if f.MULaw {
					codec = "G711U"
				}
				return &AudioInfo{Codec: codec, SampleRate: f.SampleRate, Channels: f.ChannelCount}
			case *format.Opus:
				return &AudioInfo{Codec: "Opus", SampleRate: 48000, Channels: f.ChannelCount}
			case *format.LPCM:
				return &AudioInfo{Codec: "LPCM", SampleRate: f.SampleRate, Channels: f.ChannelCount}
			case *format.MPEG1Audio:
				return &AudioInfo{Codec: "MP3", SampleRate: f.ClockRate()}
			default:
				return &AudioInfo{Codec: f.Codec(), SampleRate: f.ClockRate()}
			}
		}
	}
	return nil
}

// analyzer 统计收到的视频帧：关键帧时间、帧数、PTS 是否回退（说明有 B 帧）。
type analyzer struct {
	mu        sync.Mutex
	codec     string
	clockRate float64
	decode    func(*rtp.Packet) ([][]byte, error)
	isKey     func([][]byte) bool
	isSPS     func([]byte) bool
	sps       []byte

	keyframes []int64 // 关键帧的 PTS，最多两个
	frames    int     // 第一个关键帧之后的帧数（不含第二个关键帧）
	lastPTS   int64
	backwards bool
}

func newAnalyzer(f format.Format) (*analyzer, error) {
	a := &analyzer{clockRate: float64(f.ClockRate())}
	switch f := f.(type) {
	case *format.H264:
		dec, err := f.CreateDecoder()
		if err != nil {
			return nil, err
		}
		a.codec, a.sps = "H264", f.SPS
		a.decode = func(p *rtp.Packet) ([][]byte, error) {
			au, err := dec.Decode(p)
			if errors.Is(err, rtph264.ErrMorePacketsNeeded) || errors.Is(err, rtph264.ErrNonStartingPacketAndNoPrevious) {
				return nil, nil
			}
			return au, err
		}
		a.isKey = h264.IsRandomAccess
		a.isSPS = func(n []byte) bool { return len(n) > 0 && h264.NALUType(n[0]&0x1f) == h264.NALUTypeSPS }
	case *format.H265:
		dec, err := f.CreateDecoder()
		if err != nil {
			return nil, err
		}
		a.codec, a.sps = "H265", f.SPS
		a.decode = func(p *rtp.Packet) ([][]byte, error) {
			au, err := dec.Decode(p)
			if errors.Is(err, rtph265.ErrMorePacketsNeeded) || errors.Is(err, rtph265.ErrNonStartingPacketAndNoPrevious) {
				return nil, nil
			}
			return au, err
		}
		a.isKey = h265.IsRandomAccess
		a.isSPS = func(n []byte) bool { return len(n) > 0 && h265.NALUType((n[0]>>1)&0x3f) == h265.NALUType_SPS_NUT }
	}
	return a, nil
}

// feed 处理一个 RTP 包，收到第二个关键帧时返回 true。
func (a *analyzer) feed(pkt *rtp.Packet, pts int64) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.keyframes) >= 2 {
		return true
	}
	au, err := a.decode(pkt)
	if err != nil || au == nil {
		return false
	}
	for _, n := range au {
		if a.isSPS(n) {
			a.sps = slices.Clone(n)
		}
	}
	key := a.isKey(au)
	if len(a.keyframes) == 0 {
		if !key {
			return false // 从第一个关键帧开始统计
		}
		a.keyframes = append(a.keyframes, pts)
		a.lastPTS = pts
		return false
	}
	if pts < a.lastPTS {
		a.backwards = true
	}
	a.lastPTS = max(a.lastPTS, pts)
	if key {
		a.keyframes = append(a.keyframes, pts)
		return true
	}
	a.frames++
	return false
}

// result 在收到至少一个关键帧时返回统计结果。
func (a *analyzer) result() (VideoInfo, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.keyframes) == 0 {
		return VideoInfo{}, false
	}
	v := VideoInfo{Codec: a.codec, BFrames: a.backwards}
	spsFPS := 0.0
	if a.sps != nil {
		switch a.codec {
		case "H264":
			var s h264.SPS
			if s.Unmarshal(a.sps) == nil {
				v.Width, v.Height, spsFPS = s.Width(), s.Height(), s.FPS()
				if s.VUI != nil && s.VUI.BitstreamRestriction != nil && s.VUI.BitstreamRestriction.MaxNumReorderFrames > 0 {
					v.BFrames = true
				}
			}
		case "H265":
			var s h265.SPS
			if s.Unmarshal(a.sps) == nil {
				v.Width, v.Height, spsFPS = s.Width(), s.Height(), s.FPS()
				if n := len(s.MaxNumReorderPics); n > 0 && s.MaxNumReorderPics[n-1] > 0 {
					v.BFrames = true
				}
			}
		}
	}
	if len(a.keyframes) == 2 {
		secs := float64(a.keyframes[1]-a.keyframes[0]) / a.clockRate
		v.KeyframeInterval = round1(secs)
		// 两个关键帧之间的帧数比 SPS 中的帧率可靠：不少摄像头的 VUI 时间信息是错的
		if secs > 0 && a.frames > 0 {
			v.FPS = round1(float64(a.frames+1) / secs)
		}
	} else {
		v.KeyframeInterval = round1(float64(a.lastPTS-a.keyframes[0]) / a.clockRate)
		v.KeyframeIntervalIsMin = true
	}
	if v.FPS == 0 && spsFPS > 0 && spsFPS < 1000 {
		v.FPS = round1(spsFPS)
	}
	return v, true
}

func round1(x float64) float64 { return math.Round(x*10) / 10 }

// Hint 是根据连接测试结果给出的设置建议，客户端按代码显示文案（docs/03 §3.2）。
type Hint string

const (
	HintKeyframeIntervalLong Hint = "keyframe_interval_long" // 关键帧间隔超过 4 秒
	HintBFrames              Hint = "b_frames"               // 可能含 B 帧，浏览器 WebRTC 可能无法播放
	HintNoH264               Hint = "no_h264"                // 主码流和子码流都是 H.265
	HintSubResolutionHigh    Hint = "sub_resolution_high"    // 子码流高于 720p，移动侦测占用 CPU 较多
)

// Hints 汇总主码流和子码流的测试结果。sub 为 nil 表示没有子码流或子码流测试失败。
func Hints(main, sub *StreamInfo) []Hint {
	var out []Hint
	videos := []*VideoInfo{}
	for _, s := range []*StreamInfo{main, sub} {
		if s != nil && s.Video != nil {
			videos = append(videos, s.Video)
		}
	}
	if slices.ContainsFunc(videos, func(v *VideoInfo) bool { return v.KeyframeInterval > 4 }) {
		out = append(out, HintKeyframeIntervalLong)
	}
	if slices.ContainsFunc(videos, func(v *VideoInfo) bool { return v.BFrames }) {
		out = append(out, HintBFrames)
	}
	if len(videos) > 0 && !slices.ContainsFunc(videos, func(v *VideoInfo) bool { return v.Codec == "H264" }) {
		out = append(out, HintNoH264)
	}
	if sub != nil && sub.Video != nil && sub.Video.Width*sub.Video.Height > 1280*720 {
		out = append(out, HintSubResolutionHigh)
	}
	return out
}
