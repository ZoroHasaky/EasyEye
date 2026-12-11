package engine

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"easyeye/internal/db"
	"easyeye/internal/db/store"
	"easyeye/internal/motion"
)

// 侦测帧按 ffmpeg 输出的任意大小分块到达，worker 要按帧切开；有移动时写入片段，进程退出时结束片段。
func TestMotionWorker(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "easyeye.db"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Queries().CreateCamera(ctx, store.CreateCameraParams{Name: "门口", MainUrl: "rtsp://192.168.1.64/1", RetentionDays: 7, MotionSensitivity: 5, StreamInfo: "{}"}); err != nil {
		t.Fatal(err)
	}
	rec := motion.NewRecorder(d, slog.New(slog.NewTextHandler(io.Discard, nil)))
	var notices []motion.Notice
	rec.OnChange(func(n motion.Notice) { notices = append(notices, n) })

	w := &motionWorker{camera: 1, conf: motionConf{sensitivity: 5, masks: "[]"}, rec: rec}
	w.reset()
	frame := func(boxX int) []byte {
		f := make([]byte, motion.FrameSize)
		for i := range f {
			f[i] = 128
		}
		for y := 30; y < 60; y++ {
			for x := boxX; x < boxX+30 && boxX >= 0; x++ {
				f[y*motion.Width+x] = 250
			}
		}
		return f
	}
	var stream []byte
	for range 10 {
		stream = append(stream, frame(-1)...)
	}
	for i := range 10 {
		stream = append(stream, frame(10+i*10)...)
	}
	for len(stream) > 0 { // 每次写 7000 字节，不与帧边界对齐
		n := min(7000, len(stream))
		if _, err := w.Write(stream[:n]); err != nil {
			t.Fatal(err)
		}
		stream = stream[n:]
	}
	if got := w.frames.Load(); got != 20 {
		t.Fatalf("frames %d, want 20", got)
	}
	w.flush()
	if len(notices) != 2 || notices[0].Type != "motion.start" || notices[1].Type != "motion.end" || notices[0].EventID == 0 {
		t.Fatalf("notices %+v", notices)
	}
	evs, err := d.Queries().ListMotionEvents(ctx, store.ListMotionEventsParams{CameraID: 1, FromMs: 0, ToMs: 1 << 62})
	if err != nil || len(evs) != 1 || !evs[0].EndMs.Valid || evs[0].PeakScore <= 0 {
		t.Fatalf("events %+v %v", evs, err)
	}
}
