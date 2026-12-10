package main

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"easyeye/internal/motion"
	"easyeye/internal/mtx"
	"easyeye/internal/proc"
)

// 移动侦测原型（M0-5）：每路摄像头一个 ffmpeg 解码子码流，输出 178×100 灰度帧，由 Go 做帧差（docs/03 §7）。
const motionW, motionH = 178, 100

func (l *lab) startMotion(ctx context.Context, cam labCamera) {
	path, keyOnly := subPath(cam.ID), false
	if cam.Sub == "" { // 没有子码流：只解码主码流的关键帧
		path, keyOnly = mainPath(cam.ID), true
	}
	go func() {
		backoff := time.Second
		for ctx.Err() == nil {
			started := time.Now()
			err := l.runMotion(ctx, cam, path, keyOnly)
			if ctx.Err() != nil {
				return
			}
			if time.Since(started) > time.Minute {
				backoff = time.Second
			}
			l.log.Warn("motion decoder exited", "cam", cam.ID, "err", err, "restart_in", backoff.String())
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			backoff = min(backoff*2, 5*time.Second)
		}
	}()
}

func (l *lab) runMotion(ctx context.Context, cam labCamera, path string, keyOnly bool) error {
	c := l.auth.Issue(mtx.Grant{Action: mtx.ActionRead, Path: path})
	defer l.auth.Revoke(c)
	src := url.URL{Scheme: "rtsp", User: c.Userinfo(), Host: fmt.Sprintf("127.0.0.1:%d", l.ports.RTSP), Path: "/" + path}
	vf := fmt.Sprintf("fps=5,scale=%d:%d:flags=area,format=gray", motionW, motionH)
	args := []string{"-hide_banner", "-loglevel", "error", "-nostats", "-threads", os.Getenv("LAB_MOTION_THREADS"), "-rtsp_transport", "tcp"}
	if args[5] == "" {
		args = append(args[:4], args[6:]...)
	}
	var outOpts []string
	if keyOnly {
		// 只解码关键帧时不能再用 fps 滤镜，否则会重复输出同一帧（docs/03 §7.1）。
		// 还要关闭输出端的恒定帧率：rawvideo 默认按原帧率补齐，同一个关键帧会被重复输出几十次（M0-5 发现）
		args = append(args, "-skip_frame", "nokey")
		vf = fmt.Sprintf("scale=%d:%d:flags=area,format=gray", motionW, motionH)
		outOpts = []string{"-fps_mode", "passthrough"}
	}
	args = append(args, "-i", src.String(), "-an", "-vf", vf)
	args = append(args, outOpts...)
	args = append(args, "-f", "rawvideo", "pipe:1")

	cmd := exec.CommandContext(ctx, l.cfg.FFmpeg, args...)
	cmd.Stderr = newStderrLogger(l, fmt.Sprintf("motion:%d", cam.ID))
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	cfg := motion.Config{Width: motionW, Height: motionH, Sensitivity: 5}
	if keyOnly {
		cfg.MinStreak = 1 // 关键帧间隔可能长达数秒，不能再要求连续两帧
	}
	det := motion.New(cfg)
	frame := make([]byte, motionW*motionH)
	var prev []byte
	tr := &motion.Tracker{
		Quiet: 10 * time.Second,
		OnOpen: func(e motion.Event) {
			l.log.Info("motion start", "cam", cam.ID, "at", e.Start.Format("15:04:05.0"), "box", lastBox.String(), "score", fmt.Sprintf("%.4f", lastScore))
			if os.Getenv("LAB_MOTION_DUMP") == "1" {
				l.dumpMotion(cam.ID, e.Start, prev, frame, det)
			}
		},
		OnEnd: func(e motion.Event) {
			l.log.Info("motion end", "cam", cam.ID, "start", e.Start.Format("15:04:05.0"), "end", e.End.Format("15:04:05.0"), "peak", fmt.Sprintf("%.3f", e.Peak))
			l.recordEvent(map[string]any{"motion": cam.ID, "start": e.Start, "end": e.End, "peak": e.Peak})
		},
	}
	var frames, lighting, motionFrames int
	statsAt := time.Now()
	for {
		prev = append(prev[:0], frame...)
		if _, err := io.ReadFull(out, frame); err != nil {
			tr.Flush()
			_ = cmd.Wait()
			return fmt.Errorf("after %d frames (%d lighting): %w", frames, lighting, err)
		}
		frames++
		r := det.Feed(frame)
		if r.Lighting {
			lighting++
		}
		if r.Motion {
			motionFrames++
		}
		lastBox, lastScore = r.Box, r.Score
		tr.Observe(time.Now(), r)
		if time.Since(statsAt) >= time.Minute {
			l.log.Info("motion stats", "cam", cam.ID, "frames", frames, "motion_frames", motionFrames, "lighting", lighting)
			statsAt = time.Now()
		}
	}
}

// dumpMotion 把触发移动的前一帧、当前帧、背景和变化掩码横向拼成一张 PGM 图，便于人工查看误报原因。
func (l *lab) dumpMotion(cam int, at time.Time, prev, cur []byte, det *motion.Detector) {
	bg, changed := det.Debug()
	const w, h = motionW, motionH
	img := make([]byte, 4*w*h)
	for y := 0; y < h; y++ {
		row := img[y*4*w : (y+1)*4*w]
		for x := 0; x < w; x++ {
			i := y*w + x
			if len(prev) == len(cur) {
				row[x] = prev[i]
			}
			row[w+x] = cur[i]
			row[2*w+x] = byte(min(max(bg[i], 0), 255))
			if changed[i] {
				row[3*w+x] = 255
			}
		}
	}
	dir := filepath.Join(l.cfg.DataDir, "motion")
	_ = ensureDir(dir)
	name := filepath.Join(dir, fmt.Sprintf("cam%d-%s.pgm", cam, at.Format("150405.0")))
	_ = os.WriteFile(name, append([]byte(fmt.Sprintf("P5\n%d %d\n255\n", 4*w, h)), img...), 0o600)
}

// 最近一帧的变化区域，仅用于日志（多路摄像头同时运行时不精确，够排查用）。
var (
	lastBox   image.Rectangle
	lastScore float64
)

func (l *lab) recordEvent(v any) {
	line, _ := json.Marshal(map[string]any{"recv": time.Now().Format(time.RFC3339Nano), "event": v})
	l.mu.Lock()
	_, _ = l.events.Write(append(line, '\n'))
	l.mu.Unlock()
}

func newStderrLogger(l *lab, name string) io.Writer { return proc.NewLineWriter(l.log, name) }
