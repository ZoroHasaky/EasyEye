package engine

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"sync/atomic"
	"time"

	"easyeye/internal/motion"
	"easyeye/internal/mtx"
	"easyeye/internal/proc"
)

const (
	motionMaxBackoff = 10 * time.Second
	// ffmpeg 输出的帧比实际画面晚约 0.5 秒（docs/03 §7.3，M0-5 实测）
	motionDelay = 500 * time.Millisecond
	// 光照突变后的稳定期（docs/08 §6.1）
	motionSettle = 4 * time.Second
	// 连接测试没有测出关键帧间隔时，按 2 秒估算
	defaultKeyframeInterval = 2.0
)

// motionConf 是一路摄像头的侦测设置，任何一项变化都要重启侦测。
type motionConf struct {
	keyOnly     bool    // 没有子码流，只解码主码流的关键帧
	keyInterval float64 // 主码流的关键帧间隔（秒）
	sensitivity int
	masks       string // cameras.motion_masks 原文
}

type runningMotion struct {
	cancel context.CancelFunc
	conf   motionConf
	worker *motionWorker
}

// motionPath 是侦测读取的路径：有子码流读子码流，没有就读主码流。
func (c cameraSpec) motionPath() string {
	if c.motion.keyOnly {
		return MainPath(c.id)
	}
	return SubPath(c.id)
}

// syncMotionLocked 按设置和流的在线状态启停侦测：流在线才启动，掉线就停止，避免 ffmpeg 反复连接失败刷屏。
func (e *Engine) syncMotionLocked(online map[string]bool) {
	if e.o.Motion == nil {
		return
	}
	for id, m := range e.motions {
		s, ok := e.specs[id]
		if !ok || !s.motionOn || s.motion != m.conf || !online[s.motionPath()] {
			m.cancel()
			delete(e.motions, id)
		}
	}
	for id, s := range e.specs {
		if _, running := e.motions[id]; !running && s.motionOn && online[s.motionPath()] {
			e.startMotionLocked(s)
		}
	}
}

// startMotionLocked 启动一路摄像头的侦测：ffmpeg 解码出低分辨率画面，逐帧交给 motion.Detector（docs/03 §7）。
func (e *Engine) startMotionLocked(s cameraSpec) {
	if e.relayCtx.Err() != nil {
		return // 正在停止
	}
	ctx, cancel := context.WithCancel(e.relayCtx)
	path := s.motionPath()
	w := &motionWorker{camera: s.id, conf: s.motion, rec: e.o.Motion}
	e.motions[s.id] = runningMotion{cancel: cancel, conf: s.motion, worker: w}
	e.children.Add(1)
	go func() {
		defer e.children.Done()
		proc.Run(ctx, proc.Spec{
			Name: "motion:" + path, Path: e.o.FFmpeg, Dir: e.o.RunDir, Log: e.o.Log, MaxBackoff: motionMaxBackoff, Stdout: w,
			Args: func() ([]string, func()) {
				c := e.auth.Issue(mtx.Grant{Action: mtx.ActionRead, Path: path})
				src := url.URL{Scheme: "rtsp", User: c.Userinfo(), Host: fmt.Sprintf("127.0.0.1:%d", e.o.Ports.RTSP), Path: "/" + path}
				w.reset()
				return motion.DecodeArgs(src.String(), s.motion.keyOnly), func() {
					e.auth.Revoke(c)
					w.flush() // 解码进程退出（流断开）时结束进行中的片段
				}
			},
		})
	}()
	e.o.Log.Info("motion detection started", "camera", s.id, "path", path, "keyframes_only", s.motion.keyOnly)
}

// motionWorker 接收 ffmpeg 的标准输出，凑满一帧就做一次判定。只在解码进程的输出协程中调用，不需要加锁。
type motionWorker struct {
	camera int64
	conf   motionConf
	rec    *motion.Recorder

	det     *motion.Detector
	tracker *motion.Tracker
	frame   []byte
	n       int
	eventID int64
	frames  atomic.Int64 // 处理过的帧数，用于测试和排查
}

// reset 在每次启动 ffmpeg 前调用：丢掉不完整的帧，重新建立背景。
func (w *motionWorker) reset() {
	cfg := motion.Config{
		Width: motion.Width, Height: motion.Height, Sensitivity: w.conf.sensitivity,
		Mask: motion.Rasterize(motion.ParseMasks(w.conf.masks), motion.Width, motion.Height),
	}
	if w.conf.keyOnly {
		// 关键帧间隔可能长达数秒，单帧即判定；稳定期按关键帧数换算
		cfg.MinStreak = 1
		cfg.SettleFrames = max(1, int(math.Ceil(motionSettle.Seconds()/w.conf.keyInterval)))
	}
	w.det = motion.New(cfg)
	w.frame = make([]byte, motion.FrameSize)
	w.n = 0
	w.tracker = &motion.Tracker{
		Delay:  motionDelay,
		OnOpen: func(ev motion.Event) { w.eventID = w.rec.MotionStarted(w.camera, ev) },
		OnEnd: func(ev motion.Event) {
			w.rec.MotionEnded(w.camera, w.eventID, ev)
			w.eventID = 0
		},
	}
}

func (w *motionWorker) flush() {
	if w.tracker != nil {
		w.tracker.Flush()
	}
}

func (w *motionWorker) Write(p []byte) (int, error) {
	total := len(p)
	for len(p) > 0 {
		c := copy(w.frame[w.n:], p)
		w.n += c
		p = p[c:]
		if w.n == len(w.frame) {
			w.n = 0
			w.frames.Add(1)
			w.tracker.Observe(time.Now(), w.det.Feed(w.frame))
		}
	}
	return total, nil
}
