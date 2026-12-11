package engine

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"easyeye/internal/camera"
	"easyeye/internal/db/store"
	"easyeye/internal/media"
	"easyeye/internal/motion"
	"easyeye/internal/mtx"
	"easyeye/internal/proc"
)

const (
	apiReadyTimeout   = 15 * time.Second
	reconcileInterval = 30 * time.Second
	statusInterval    = 5 * time.Second
	relayMaxBackoff   = 5 * time.Second
)

// Cameras 是 engine 需要的摄像头数据，由 *camera.Service 实现。
type Cameras interface {
	List(ctx context.Context) ([]store.Camera, error)
	Credentials(c store.Camera) (username, password string, err error)
}

type Options struct {
	MediaMTX string // MediaMTX 可执行文件
	FFmpeg   string // ffmpeg 可执行文件
	Ports    mtx.Ports
	// RunDir 存放生成的 mediamtx.yml（含摄像头密码），应在 tmpfs 上，权限 0700
	RunDir        string
	RecordingsDir string
	Cameras       Cameras
	// ICEInterfaces 只从这些网卡取 WebRTC 候选地址，为空表示全部网卡
	ICEInterfaces []string
	// AdditionalHosts 是外网访问设置中的公网 IP 或域名
	AdditionalHosts []string
	Debug           bool
	// Segments 接收录像文件的创建和完成事件（*recording.Indexer），可以为空
	Segments SegmentHandler
	// RecordingPaused 为 true 时所有摄像头都不录像（存储空间不足，docs/03 §6.2），可以为空
	RecordingPaused func() bool
	// Motion 保存移动片段（docs/03 §7），为空时不做移动侦测
	Motion *motion.Recorder
	// NoHooks 不设置 MediaMTX 钩子。只用于测试：测试中 os.Executable 是测试程序本身
	NoHooks bool
	Log     *slog.Logger
}

// SegmentHandler 处理 MediaMTX 的录像钩子。path 是录像文件的绝对路径。
type SegmentHandler interface {
	SegmentCreated(ctx context.Context, path string)
	SegmentCompleted(ctx context.Context, path string)
}

// Status 是一个摄像头的实时状态（docs/03 §2.5）。
type Status struct {
	Online      bool // 主码流已拉到
	SubOnline   bool
	Recording   bool
	BitrateKbps int // 主码流从摄像头收到的码率
	Viewers     int // 正在观看主码流和子码流的客户端数
}

type Engine struct {
	o         Options
	auth      *mtx.Authorizer
	server    mtx.Credential
	api       *apiClient
	hookToken string
	exe       string
	trigger   chan struct{}
	children  sync.WaitGroup
	relayCtx  context.Context
	stopRelay context.CancelFunc

	mu        sync.Mutex
	specs     map[int64]cameraSpec
	relays    map[int64]runningRelay
	motions   map[int64]runningMotion
	online    map[string]bool  // 最近一次状态采集时在线的路径
	observed  map[int64]string // 拉到流后观察到的主码流音频编码；"none" 表示没有音频
	status    map[int64]Status
	lastBytes map[string]uint64
	lastAt    time.Time

	proxy *media.Proxy
	snap  snapshots
}

func New(o Options) (*Engine, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	// 子进程的工作目录是 RunDir，相对路径会按 RunDir 解析，所以先换成绝对路径
	for _, p := range []*string{&o.MediaMTX, &o.FFmpeg} {
		if found, err := exec.LookPath(*p); err == nil {
			*p = found
		}
	}
	for _, p := range []*string{&o.MediaMTX, &o.FFmpeg, &o.RunDir, &o.RecordingsDir} {
		if *p != "" && !filepath.IsAbs(*p) && strings.ContainsAny(*p, `/\`) {
			if abs, err := filepath.Abs(*p); err == nil {
				*p = abs
			}
		}
	}
	a := mtx.NewAuthorizer()
	e := &Engine{
		o: o, auth: a, server: a.Issue(), hookToken: randToken(), exe: exe, trigger: make(chan struct{}, 1),
		specs: map[int64]cameraSpec{}, relays: map[int64]runningRelay{}, motions: map[int64]runningMotion{},
		online: map[string]bool{}, observed: map[int64]string{},
		status: map[int64]Status{}, lastBytes: map[string]uint64{},
	}
	e.api = newAPIClient(o.Ports.API, e.server)
	e.proxy = &media.Proxy{
		WebRTCBase: fmt.Sprintf("http://127.0.0.1:%d", o.Ports.WebRTC),
		HLSBase:    fmt.Sprintf("http://127.0.0.1:%d", o.Ports.HLS),
		Cred:       e.server,
		SessionURL: func(id string) string { return "/api/v1/media/whep/" + id },
	}
	e.snap = snapshots{cache: map[int64]snapshot{}, inflight: map[int64]chan struct{}{}, sem: make(chan struct{}, maxSnapshotJobs),
		onvif: map[onvifConf]onvifSnapshot{}}
	return e, nil
}

// Start 启动内部接口和 MediaMTX，等待控制 API 就绪并同步一次路径。ctx 结束后依次停止中继和 MediaMTX，
// 用 Wait 等待它们退出（docs/03 §1.1、§1.3）。
func (e *Engine) Start(ctx context.Context) error {
	if err := os.MkdirAll(e.o.RunDir, 0o700); err != nil {
		return fmt.Errorf("run dir: %w", err)
	}
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", e.o.Ports.Internal))
	if err != nil {
		return fmt.Errorf("internal listener: %w", err)
	}
	mux := http.NewServeMux()
	mux.Handle("POST /internal/mediamtx/auth", e.auth)
	mux.HandleFunc("POST /internal/hook", e.handleHook)
	internal := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = internal.Serve(l) }()
	e.auth.OnDecision = func(r mtx.AuthRequest, allowed bool) {
		if !allowed && r.User != "" {
			e.o.Log.Debug("mediamtx auth denied", "action", r.Action, "path", r.Path, "protocol", r.Protocol, "ip", r.IP)
		}
	}

	// MediaMTX 在 ctx 结束时才停；中继先停（docs/03 §1.3）
	mtxCtx, stopMTX := context.WithCancel(context.Background())
	e.relayCtx, e.stopRelay = context.WithCancel(context.Background())
	hookURL := fmt.Sprintf("http://127.0.0.1:%d/internal/hook", e.o.Ports.Internal)
	confPath := filepath.Join(e.o.RunDir, "mediamtx.yml")
	mtxDone := make(chan struct{})
	e.children.Add(1)
	go func() {
		defer e.children.Done()
		defer close(mtxDone)
		proc.Run(mtxCtx, proc.Spec{
			Name: "mediamtx", Path: e.o.MediaMTX, Dir: e.o.RunDir, Log: e.o.Log,
			// 每次启动前按数据库重新生成配置：MediaMTX 异常退出重启后，路径仍然与数据库一致
			Args: func() ([]string, func()) {
				if err := e.writeConfig(context.Background(), confPath); err != nil {
					e.o.Log.Error("write mediamtx config", "err", err)
				}
				return []string{confPath}, nil
			},
			Env: []string{"EASYEYE_HOOK_URL=" + hookURL, "EASYEYE_HOOK_TOKEN=" + e.hookToken},
		})
	}()
	go func() {
		<-ctx.Done()
		e.stopRelay()
		e.mu.Lock()
		clear(e.relays)
		clear(e.motions)
		e.mu.Unlock()
		// 留一点时间让中继先退出，MediaMTX 再写完当前录像片段
		time.Sleep(500 * time.Millisecond)
		stopMTX()
		// MediaMTX 退出前还会调用钩子（最后一个录像片段的 segment-complete），内部接口要等它退出后再关
		<-mtxDone
		sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = internal.Shutdown(sctx)
	}()

	if err := e.waitReady(ctx); err != nil {
		return err
	}
	if err := checkLoopbackOnly(e.o.Ports.LoopbackOnly()); err != nil {
		return err
	}
	if err := e.reconcile(ctx); err != nil {
		e.o.Log.Warn("initial path sync", "err", err)
	}
	go e.loop(ctx)
	e.o.Log.Info("mediamtx ready", "api", e.o.Ports.API, "rtsp", e.o.Ports.RTSP, "webrtc", e.o.Ports.WebRTCMedia)
	return nil
}

// Wait 等待 MediaMTX 和中继退出。
func (e *Engine) Wait() { e.children.Wait() }

func (e *Engine) waitReady(ctx context.Context) error {
	deadline := time.Now().Add(apiReadyTimeout)
	for {
		err := e.api.ping(ctx)
		if err == nil {
			return nil
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			return fmt.Errorf("mediamtx control API not ready after %v: %w", apiReadyTimeout, err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// Healthy 供健康检查使用：MediaMTX 控制 API 可用（docs/03 §11.3）。
func (e *Engine) Healthy(ctx context.Context) error { return e.api.ping(ctx) }

// Trigger 在摄像头增删改后调用，尽快同步 MediaMTX 的路径（docs/03 §2.4）。
func (e *Engine) Trigger() {
	select {
	case e.trigger <- struct{}{}:
	default:
	}
}

func (e *Engine) CameraStatus(id int64) (Status, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, ok := e.status[id]
	return s, ok
}

func (e *Engine) loop(ctx context.Context) {
	reconcile := time.NewTicker(reconcileInterval)
	status := time.NewTicker(statusInterval)
	defer reconcile.Stop()
	defer status.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.trigger:
		case <-reconcile.C:
		case <-status.C:
			e.collect(ctx)
			continue
		}
		if err := e.reconcile(ctx); err != nil && ctx.Err() == nil {
			e.o.Log.Warn("path sync", "err", err)
		}
	}
}

// cameraSpecs 从数据库读出启用的摄像头，拼出带账号密码的拉流地址。
func (e *Engine) cameraSpecs(ctx context.Context) ([]cameraSpec, error) {
	cams, err := e.o.Cameras.List(ctx)
	if err != nil {
		return nil, err
	}
	paused := e.o.RecordingPaused != nil && e.o.RecordingPaused()
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []cameraSpec
	for _, c := range cams {
		if c.Enabled == 0 {
			continue
		}
		user, pass, err := e.o.Cameras.Credentials(c)
		if err != nil {
			e.o.Log.Error("camera credentials", "camera", c.ID, "err", err)
			continue
		}
		s := cameraSpec{
			id: c.ID, record: c.RecordEnabled == 1 && !paused, recordAudio: c.RecordAudio == 1,
			mainSource: camera.MustParse(c.MainUrl).WithCredentials(user, pass),
		}
		info := camera.ParseStoredInfo(c.StreamInfo)
		if c.SubUrl != "" {
			s.subSource = camera.MustParse(c.SubUrl).WithCredentials(user, pass)
		}
		if c.OnvifPort.Valid {
			if u, err := url.Parse(c.MainUrl); err == nil {
				s.onvif = onvifConf{host: u.Hostname(), port: int(c.OnvifPort.Int64), username: user, password: pass}
			}
		}
		s.motionOn = c.MotionEnabled == 1
		s.motion = motionConf{keyOnly: c.SubUrl == "", sensitivity: int(c.MotionSensitivity), masks: c.MotionMasks}
		if s.motion.keyOnly {
			s.motion.keyInterval = defaultKeyframeInterval
			if info.Main != nil && info.Main.Video != nil && info.Main.Video.KeyframeInterval > 0 {
				s.motion.keyInterval = info.Main.Video.KeyframeInterval
			}
		}
		codec, known, none := audioCodec(info)
		if obs, ok := e.observed[c.ID]; ok {
			codec, known, none = obs, true, obs == "none"
		}
		if known {
			s.audio, s.noAudio = codec, none
		}
		out = append(out, s)
	}
	return out, nil
}

func (e *Engine) writeConfig(ctx context.Context, path string) error {
	conf := mtx.NewConfig(mtx.Options{
		Ports: e.o.Ports, AuthURL: fmt.Sprintf("http://127.0.0.1:%d/internal/mediamtx/auth", e.o.Ports.Internal),
		RecordingsDir: filepath.ToSlash(e.o.RecordingsDir), HookCommand: e.hookCommand(),
		AdditionalICE: e.o.AdditionalHosts, ICEInterfaces: e.o.ICEInterfaces, LogLevel: e.logLevel(),
	})
	specs, err := e.cameraSpecs(ctx)
	if err != nil {
		return err
	}
	conf.Paths = desiredPaths(specs)
	out, err := conf.Marshal()
	if err != nil {
		return err
	}
	// 配置里有摄像头密码
	return os.WriteFile(path, out, 0o600)
}

func (e *Engine) logLevel() string {
	if e.o.Debug {
		return "debug"
	}
	return "info"
}

var ourPath = regexp.MustCompile(`^cam_(\d+)_(main|sub|main_src)$`)

// reconcile 以数据库为准修正 MediaMTX 中的路径，并停掉不再需要的中继（docs/03 §2.4）。
func (e *Engine) reconcile(ctx context.Context) error {
	specs, err := e.cameraSpecs(ctx)
	if err != nil {
		return err
	}
	desired := desiredPaths(specs)
	actual, err := e.api.configPaths(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for name, d := range desired {
		a, ok := actual[name]
		switch {
		case !ok:
			if err := e.api.addPath(ctx, name, d); err != nil {
				errs = append(errs, err)
				continue
			}
			e.o.Log.Info("mediamtx path added", "path", name)
		case !samePath(a, d):
			if err := e.api.replacePath(ctx, name, d); err != nil {
				errs = append(errs, err)
				continue
			}
			e.o.Log.Info("mediamtx path updated", "path", name)
		}
	}
	for name := range actual {
		if _, ok := desired[name]; !ok {
			if err := e.api.deletePath(ctx, name); err != nil {
				errs = append(errs, err)
				continue
			}
			e.o.Log.Info("mediamtx path removed", "path", name)
		}
	}

	e.mu.Lock()
	e.specs = map[int64]cameraSpec{}
	for _, s := range specs {
		e.specs[s.id] = s
	}
	for id, r := range e.relays {
		s, ok := e.specs[id]
		if ok && s.mode() == r.mode {
			continue
		}
		r.cancel()
		delete(e.relays, id)
		e.o.Log.Info("relay stopped", "camera", id)
		// 只是改了是否保留音频（例如关闭了“录制声音”）：立即按新方式重启，不等下一次状态采集
		if ok && s.mode() != relayNone {
			e.startRelayLocked(s)
		}
	}
	for id := range e.status {
		if _, ok := e.specs[id]; !ok {
			delete(e.status, id)
		}
	}
	e.syncMotionLocked(e.online)
	alive := maps.Clone(e.specs)
	e.mu.Unlock()
	// 停用或删除的摄像头不再返回旧截图
	e.snap.mu.Lock()
	for id := range e.snap.cache {
		if _, ok := alive[id]; !ok {
			delete(e.snap.cache, id)
		}
	}
	e.snap.mu.Unlock()
	return errors.Join(errs...)
}

func samePath(a pathConf, d mtx.Path) bool {
	if a.Source != d.Source || a.Record != (d.Record != nil && *d.Record) {
		return false
	}
	return d.RTSPTransport == "" || a.RTSPTransport == d.RTSPTransport
}

// collect 读取路径状态（docs/03 §2.5），顺便做两件事：
//   - 音频编码还不知道的摄像头，根据拉到的音轨决定是否需要中继；
//   - 原始流在线但中继没在运行（钩子没送到等情况）时启动中继，原始流掉线时停止。
func (e *Engine) collect(ctx context.Context) {
	items, err := e.api.paths(ctx)
	if err != nil {
		if ctx.Err() == nil {
			e.o.Log.Warn("mediamtx paths", "err", err)
		}
		return
	}
	now := time.Now()
	e.mu.Lock()
	secs := now.Sub(e.lastAt).Seconds()
	e.lastAt = now
	byName := map[string]pathStatus{}
	for _, p := range items {
		byName[p.Name] = p
	}
	changed := false
	status := map[int64]Status{}
	online := map[string]bool{}
	for _, p := range items {
		online[p.Name] = p.Online
	}
	for id, s := range e.specs {
		src := MainPath(id)
		if s.mode() != relayNone {
			src = SourcePath(id)
		}
		main, sub, in := byName[MainPath(id)], byName[SubPath(id)], byName[src]
		// 中继读的是原始流，不计入主码流的读者
		st := Status{Online: main.Online, SubOnline: sub.Online, Recording: main.Recording, Viewers: main.ReaderCount + sub.ReaderCount}
		if _, ok := e.motions[id]; ok && st.Viewers > 0 {
			st.Viewers-- // 移动侦测也是读者
		}
		if prev, ok := e.lastBytes[src]; ok && secs > 0 && in.InboundBytes >= prev {
			st.BitrateKbps = int(float64(in.InboundBytes-prev) * 8 / secs / 1000)
		}
		e.lastBytes[src] = in.InboundBytes
		status[id] = st

		if s.audio == "" && !s.noAudio && in.Online && len(in.Tracks) > 0 {
			obs := "none"
			for _, t := range in.Tracks {
				if mtxAudioCodecs[t.Codec] {
					obs = t.Codec
					break
				}
			}
			if e.observed[id] != obs {
				e.observed[id] = obs
				changed = true
				e.o.Log.Info("camera audio detected", "camera", id, "codec", obs)
			}
		}
		if s.mode() != relayNone {
			r, running := e.relays[id]
			switch {
			case in.Online && !running:
				e.startRelayLocked(s)
			case !in.Online && running:
				r.cancel()
				delete(e.relays, id)
			}
		}
	}
	e.status = status
	e.online = online
	e.syncMotionLocked(online)
	e.mu.Unlock()
	if changed {
		e.Trigger()
	}
}

// hookEvent 是 `easyeye hook` 转发的 MediaMTX 事件。
type hookEvent struct {
	Event           string `json:"event"`
	Path            string `json:"path"`
	SegmentPath     string `json:"segmentPath,omitempty"`
	SegmentDuration string `json:"segmentDuration,omitempty"`
	SourceType      string `json:"sourceType,omitempty"`
}

func (e *Engine) handleHook(w http.ResponseWriter, r *http.Request) {
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Hook-Token")), []byte(e.hookToken)) != 1 {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	var ev hookEvent
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&ev); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)

	m := ourPath.FindStringSubmatch(ev.Path)
	if m == nil {
		return
	}
	id, _ := strconv.ParseInt(m[1], 10, 64)
	switch ev.Event {
	case "segment-create", "segment-complete":
		e.o.Log.Debug("recording segment", "event", ev.Event, "path", ev.Path, "file", filepath.Base(ev.SegmentPath), "duration", ev.SegmentDuration)
		if e.o.Segments == nil || m[2] != "main" || ev.SegmentPath == "" {
			return
		}
		// 钩子请求已经返回，解析不占用 MediaMTX 的钩子进程
		ctx := context.WithoutCancel(r.Context())
		if ev.Event == "segment-create" {
			e.o.Segments.SegmentCreated(ctx, ev.SegmentPath)
		} else {
			e.o.Segments.SegmentCompleted(ctx, ev.SegmentPath)
		}
	case "path-available", "path-unavailable":
		e.o.Log.Info("mediamtx path "+strings.TrimPrefix(ev.Event, "path-"), "path", ev.Path, "source", ev.SourceType)
		if m[2] != "main_src" {
			return
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		s, ok := e.specs[id]
		r, running := e.relays[id]
		switch {
		case ev.Event == "path-available" && ok && s.mode() != relayNone && !running:
			e.startRelayLocked(s)
		case ev.Event == "path-unavailable" && running:
			r.cancel()
			delete(e.relays, id)
		}
	}
}

// startRelayLocked 启动音频中继：从 cam_N_main_src 读取原始流，视频直接复制，音频转为 Opus 或去掉，推到 cam_N_main
// （docs/02 §5.2）。每次启动都签发只能读原始流、推主码流的临时凭据，进程退出后吊销（docs/03 §2.3）。
func (e *Engine) startRelayLocked(s cameraSpec) {
	if e.relayCtx.Err() != nil {
		return // 正在停止
	}
	ctx, cancel := context.WithCancel(e.relayCtx)
	mode := s.mode()
	e.relays[s.id] = runningRelay{cancel: cancel, mode: mode}
	src, dst := SourcePath(s.id), MainPath(s.id)
	rtspURL := func(c mtx.Credential, path string) string {
		u := url.URL{Scheme: "rtsp", User: c.Userinfo(), Host: fmt.Sprintf("127.0.0.1:%d", e.o.Ports.RTSP), Path: "/" + path}
		return u.String()
	}
	e.children.Add(1)
	go func() {
		defer e.children.Done()
		proc.Run(ctx, proc.Spec{
			Name: "relay:" + dst, Path: e.o.FFmpeg, Dir: e.o.RunDir, Log: e.o.Log, MaxBackoff: relayMaxBackoff,
			Args: func() ([]string, func()) {
				c := e.auth.Issue(mtx.Grant{Action: mtx.ActionRead, Path: src}, mtx.Grant{Action: mtx.ActionPublish, Path: dst})
				return relayArgs(mode, rtspURL(c, src), rtspURL(c, dst)), func() { e.auth.Revoke(c) }
			},
		})
	}()
	e.o.Log.Info("relay started", "camera", s.id, "audio", map[relayMode]string{relayTranscode: "opus", relayStripped: "none"}[mode])
}

func relayArgs(mode relayMode, in, out string) []string {
	args := []string{
		"-hide_banner", "-loglevel", "warning", "-nostats",
		// 缩短探测：探测期间积压的帧会在启动时集中发出，使第一个录像文件的起始时间偏晚 1.5～1.9 秒；
		// 但不能完全不探测，否则拿不到视频分辨率，RTSP 推流会失败（docs/08 §3.4）
		"-fflags", "nobuffer", "-fpsprobesize", "0", "-probesize", "1000000", "-analyzeduration", "3000000",
		"-rtsp_transport", "tcp", "-i", in,
		"-map", "0:v:0", "-c:v", "copy",
	}
	if mode == relayTranscode {
		// 显式指定声道和采样率：探测很短时编码器偶尔拿不到参数导致启动失败
		args = append(args, "-map", "0:a:0", "-c:a", "libopus", "-b:a", "32k", "-ac", "1", "-ar", "48000")
	} else {
		args = append(args, "-an")
	}
	return append(args, "-f", "rtsp", "-rtsp_transport", "tcp", out)
}

func randToken() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// runningRelay 是正在运行的中继，记录启动时的方式：方式变了（例如关闭了录制声音）要重启
type runningRelay struct {
	cancel context.CancelFunc
	mode   relayMode
}

func (e *Engine) hookCommand() string {
	if e.o.NoHooks {
		return ""
	}
	return filepath.ToSlash(e.exe) + " hook"
}
