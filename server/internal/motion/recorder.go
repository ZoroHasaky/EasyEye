package motion

import (
	"context"
	"database/sql"
	"log/slog"
	"sync/atomic"
	"time"

	"easyeye/internal/db"
	"easyeye/internal/db/store"
)

// Notice 是移动片段开始或结束的通知，通过 WebSocket 推送（docs/03 §9.3）。
type Notice struct {
	Type     string // motion.start、motion.end
	CameraID int64
	EventID  int64
	Start    time.Time
	End      time.Time // motion.start 时为零值
}

// Recorder 把移动片段写入数据库（motion_events 表，docs/03 §7.3），并通知 OnChange。
type Recorder struct {
	db       *db.DB
	log      *slog.Logger
	onChange atomic.Pointer[func(Notice)]
}

const writeTimeout = 5 * time.Second

func NewRecorder(d *db.DB, log *slog.Logger) *Recorder { return &Recorder{db: d, log: log} }

// OnChange 设置片段开始和结束时的回调（推送 WebSocket 消息）。回调在侦测协程中调用，不能阻塞。
// 可以在侦测运行后再设置：接口服务在媒体引擎之后创建。
func (r *Recorder) OnChange(f func(Notice)) { r.onChange.Store(&f) }

func (r *Recorder) notify(n Notice) {
	if f := r.onChange.Load(); f != nil {
		(*f)(n)
	}
}

// CloseOpen 结束上次运行时没有结束的片段（进程意外退出），在启动侦测之前调用。
func (r *Recorder) CloseOpen(ctx context.Context) error {
	n, err := r.db.Queries().CloseOpenMotionEvents(ctx)
	if n > 0 {
		r.log.Info("motion: closed unfinished events", "events", n)
	}
	return err
}

// MotionStarted 记录片段开始，返回片段 ID。写入失败时返回 0。
func (r *Recorder) MotionStarted(cameraID int64, e Event) int64 {
	ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
	defer cancel()
	id, err := r.db.Queries().CreateMotionEvent(ctx, store.CreateMotionEventParams{
		CameraID: cameraID, StartMs: e.Start.UnixMilli(), PeakScore: e.Peak,
	})
	if err != nil {
		r.log.Warn("motion: save event", "camera", cameraID, "err", err)
		return 0
	}
	r.log.Debug("motion start", "camera", cameraID, "event", id)
	r.notify(Notice{Type: "motion.start", CameraID: cameraID, EventID: id, Start: e.Start})
	return id
}

// MotionEnded 记录片段结束。
func (r *Recorder) MotionEnded(cameraID, id int64, e Event) {
	if id == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
	defer cancel()
	err := r.db.Queries().FinishMotionEvent(ctx, store.FinishMotionEventParams{
		EndMs: sqlInt(e.End.UnixMilli()), PeakScore: e.Peak, ID: id,
	})
	if err != nil {
		r.log.Warn("motion: finish event", "camera", cameraID, "event", id, "err", err)
		return
	}
	r.log.Debug("motion end", "camera", cameraID, "event", id, "seconds", e.End.Sub(e.Start).Seconds(), "peak", e.Peak)
	r.notify(Notice{Type: "motion.end", CameraID: cameraID, EventID: id, Start: e.Start, End: e.End})
}

func sqlInt(v int64) sql.NullInt64 { return sql.NullInt64{Int64: v, Valid: true} }
