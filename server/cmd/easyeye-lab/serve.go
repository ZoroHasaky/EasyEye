package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"easyeye/internal/logging"
	"easyeye/internal/mtx"
	"easyeye/internal/proc"
)

type lab struct {
	cfg       *labConfig
	log       *slog.Logger
	ctx       context.Context
	auth      *mtx.Authorizer
	server    mtx.Credential // 服务端凭据，只在本进程内使用
	ports     mtx.Ports
	hookToken string
	labToken  string // 测试页面的访问令牌（M0-3）

	mu       sync.Mutex
	relays   map[string]context.CancelFunc
	seenAuth map[string]bool
	events   *os.File
}

func serve(configPath string) error {
	cfg, err := loadLabConfig(configPath)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	l := &lab{
		cfg: cfg, ctx: ctx, log: logging.New(os.Stdout, slog.LevelInfo),
		auth: mtx.NewAuthorizer(), ports: mtx.PortsFromBase(cfg.PortBase, cfg.WebRTCPort),
		hookToken: token(), labToken: labCode(), relays: map[string]context.CancelFunc{}, seenAuth: map[string]bool{},
	}
	l.server = l.auth.Issue()
	l.auth.OnDecision = l.onAuthDecision

	runDir, recDir := filepath.Join(cfg.DataDir, "run"), filepath.Join(cfg.DataDir, "recordings")
	for _, d := range []string{runDir, recDir} {
		if err := ensureDir(d); err != nil {
			return err
		}
	}
	if l.events, err = os.OpenFile(filepath.Join(cfg.DataDir, "events.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err != nil {
		return err
	}
	defer l.events.Close()

	internalAddr := fmt.Sprintf("127.0.0.1:%d", cfg.PortBase+80)
	mux := http.NewServeMux()
	mux.Handle("POST /internal/mediamtx/auth", l.auth)
	mux.HandleFunc("POST /internal/hook", l.handleHook)
	go func() {
		if err := http.ListenAndServe(internalAddr, mux); err != nil {
			l.log.Error("internal listener", "err", err)
			stop()
		}
	}()

	confPath, err := l.writeMediaMTXConfig(runDir, recDir, "http://"+internalAddr+"/internal/mediamtx/auth")
	if err != nil {
		return err
	}
	go proc.Run(ctx, proc.Spec{
		Name: "mediamtx", Path: cfg.MediaMTX, Log: l.log,
		Args: func() ([]string, func()) { return []string{confPath}, nil },
		Env:  []string{"EASYEYE_HOOK_URL=http://" + internalAddr + "/internal/hook", "EASYEYE_HOOK_TOKEN=" + l.hookToken},
	})
	go l.statusLoop(ctx)
	go l.servePublic(ctx)
	if cfg.RetentionMinutes > 0 {
		go l.retentionLoop(ctx, recDir, time.Duration(cfg.RetentionMinutes)*time.Minute)
	}
	if os.Getenv("LAB_MOTION") != "0" {
		go func() {
			time.Sleep(5 * time.Second) // 等 MediaMTX 拉到流
			for _, c := range cfg.Cameras {
				l.startMotion(ctx, c)
			}
		}()
	}

	<-ctx.Done()
	l.log.Info("stopping")
	time.Sleep(2 * time.Second) // 留时间给子进程退出
	return nil
}

func (l *lab) writeMediaMTXConfig(runDir, recDir, authURL string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	conf := mtx.NewConfig(mtx.Options{
		Ports: l.ports, AuthURL: authURL, RecordingsDir: slash(recDir),
		HookCommand: slash(exe) + " hook", SegmentMinutes: l.cfg.SegmentMinutes,
		ICEInterfaces: l.cfg.WebRTCInterfaces,
	})
	yes := true
	for _, c := range l.cfg.Cameras {
		main, err := c.sourceURL(c.Main)
		if err != nil {
			return "", fmt.Errorf("camera %d: %w", c.ID, err)
		}
		if c.RelayAudio {
			conf.Paths[srcPath(c.ID)] = mtx.Path{Source: main, RTSPTransport: "tcp"}
			conf.Paths[mainPath(c.ID)] = mtx.Path{Record: &yes} // 由音频中继推流
		} else {
			conf.Paths[mainPath(c.ID)] = mtx.Path{Source: main, RTSPTransport: "tcp", Record: &yes}
		}
		if c.Sub != "" {
			sub, err := c.sourceURL(c.Sub)
			if err != nil {
				return "", fmt.Errorf("camera %d sub: %w", c.ID, err)
			}
			conf.Paths[subPath(c.ID)] = mtx.Path{Source: sub, RTSPTransport: "tcp"}
		}
	}
	out, err := conf.Marshal()
	if err != nil {
		return "", err
	}
	p := filepath.Join(runDir, "mediamtx.yml")
	return p, writeSecret(p, out)
}

// onAuthDecision 记录每种（操作、协议、结果）组合第一次出现的请求，用于核对 http 鉴权在各协议上的行为（M0-2）。
func (l *lab) onAuthDecision(r mtx.AuthRequest, allowed bool) {
	who := "anonymous"
	switch {
	case r.User == l.server.User:
		who = "server"
	case r.User != "":
		who = "child"
	}
	key := fmt.Sprintf("%s|%s|%s|%v", r.Action, r.Protocol, who, allowed)
	l.mu.Lock()
	first := !l.seenAuth[key]
	l.seenAuth[key] = true
	l.mu.Unlock()
	if first {
		l.log.Info("auth", "action", r.Action, "protocol", r.Protocol, "path", r.Path, "who", who,
			"allowed", allowed, "ip", r.IP, "has_token", r.Token != "", "query", r.Query != "")
	}
}

func (l *lab) handleHook(w http.ResponseWriter, r *http.Request) {
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Hook-Token")), []byte(l.hookToken)) != 1 {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	var ev hookEvent
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&ev); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)

	rec := map[string]any{"recv": time.Now().Format(time.RFC3339Nano), "event": ev}
	line, _ := json.Marshal(rec)
	l.mu.Lock()
	_, _ = l.events.Write(append(line, '\n'))
	l.mu.Unlock()
	l.log.Info("hook", "event", ev.Event, "path", ev.Path, "segment", filepath.Base(ev.SegmentPath), "duration", ev.SegmentDuration)

	if strings.HasSuffix(ev.Path, "_main_src") {
		switch ev.Event {
		case "path-available":
			l.startRelay(ev.Path)
		case "path-unavailable":
			l.stopRelay(ev.Path)
		}
	}
}

// startRelay 启动音频中继：从 cam_N_main_src 读取原始流，视频直通、音频转 Opus，推到 cam_N_main（docs/02 §5.2）。
// 每次启动都签发只能操作这两个路径的临时凭据，进程退出后吊销。
func (l *lab) startRelay(src string) {
	dst := strings.TrimSuffix(src, "_src")
	l.mu.Lock()
	if _, ok := l.relays[src]; ok {
		l.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(l.ctx)
	l.relays[src] = cancel
	l.mu.Unlock()

	rtspURL := func(c mtx.Credential, path string) string {
		u := url.URL{Scheme: "rtsp", User: c.Userinfo(), Host: fmt.Sprintf("127.0.0.1:%d", l.ports.RTSP), Path: "/" + path}
		return u.String()
	}
	go proc.Run(ctx, proc.Spec{
		Name: "relay:" + dst, Path: l.cfg.FFmpeg, Log: l.log, MaxBackoff: 5 * time.Second,
		Args: func() ([]string, func()) {
			c := l.auth.Issue(mtx.Grant{Action: mtx.ActionRead, Path: src}, mtx.Grant{Action: mtx.ActionPublish, Path: dst})
			return []string{
				"-hide_banner", "-loglevel", "warning", "-nostats",
				// 缩短探测：探测期间缓存的帧会在启动时集中发出，使 MediaMTX 按接收时间给第一个录像文件
				// 打的起始时间偏晚（默认参数下实测 1.5～1.9 秒）。不做帧率估计，拿到编码参数就开始转发；
				// 但不能完全不探测，否则拿不到视频分辨率，RTSP 推流会失败（M0-2）
				"-fflags", "nobuffer", "-fpsprobesize", "0", "-probesize", "1000000", "-analyzeduration", "3000000",
				"-rtsp_transport", "tcp", "-i", rtspURL(c, src),
				// 显式指定输出声道和采样率：不探测输入时，编码器偶尔拿不到参数导致启动失败（M0-2）
				"-map", "0:v:0", "-map", "0:a:0", "-c:v", "copy", "-c:a", "libopus", "-b:a", "32k", "-ac", "1", "-ar", "48000",
				"-f", "rtsp", "-rtsp_transport", "tcp", rtspURL(c, dst),
			}, func() { l.auth.Revoke(c) }
		},
	})
	l.log.Info("relay started", "src", src, "dst", dst)
}

func (l *lab) stopRelay(src string) {
	l.mu.Lock()
	cancel, ok := l.relays[src]
	delete(l.relays, src)
	l.mu.Unlock()
	if ok {
		cancel()
		l.log.Info("relay stopped", "src", src)
	}
}

// statusLoop 每 10 秒打印一次各路径的状态和码率（docs/03 §2.5）。
func (l *lab) statusLoop(ctx context.Context) {
	last := map[string]float64{}
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		items, err := l.paths(ctx)
		if err != nil {
			l.log.Warn("status", "err", err)
			continue
		}
		var parts []string
		for _, it := range items {
			name, _ := it["name"].(string)
			bytes, _ := it["bytesReceived"].(float64)
			kbps := (bytes - last[name]) * 8 / 10 / 1000
			last[name] = bytes
			readers, _ := it["readers"].([]any)
			parts = append(parts, fmt.Sprintf("%s ready=%v %.0fkbps readers=%d", name, it["ready"], kbps, len(readers)))
		}
		l.log.Info("paths: " + strings.Join(parts, " | "))
	}
}

func (l *lab) paths(ctx context.Context) ([]map[string]any, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/v3/paths/list?itemsPerPage=1000", l.ports.API), nil)
	req.SetBasicAuth(l.server.User, l.server.Pass)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("paths/list: HTTP %d", resp.StatusCode)
	}
	var body struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err
	}
	return body.Items, nil
}

func token() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// labCode 是测试页面的访问码：8 位数字，方便在手机上输入。可以用 LAB_TOKEN 固定。实验台只在开发时运行。
func labCode() string {
	if v := os.Getenv("LAB_TOKEN"); v != "" {
		return v
	}
	n, err := rand.Int(rand.Reader, big.NewInt(100_000_000))
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%08d", n.Int64())
}
