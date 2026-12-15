package recording

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

	"easyeye/internal/db"
	"easyeye/internal/db/store"
)

const (
	retentionInterval = 10 * time.Minute
	watermarkInterval = 30 * time.Second
	deleteBatch       = 200
	gb                = 1 << 30
	// SettingStoragePaused 记录是否因空间不足暂停了录像（docs/03 §6.2），生成 MediaMTX 配置时以它为准
	SettingStoragePaused = "storage.paused"
	// SettingStorageThreshold 是管理员设置的水位阈值（字节），没有设置或为 0 时按卷容量自动计算
	SettingStorageThreshold = "storage.threshold_bytes"
	// MinThreshold 是阈值的下限：再低的话 MediaMTX 写满磁盘前来不及删除
	MinThreshold = 1 * gb
	// SettingStorageLimit 是所有录像合计的容量上限（字节），没有设置或为 0 时不限制（docs/03 §6.4）
	SettingStorageLimit = "storage.limit_bytes"
	// MinLimit 是容量上限的下限
	MinLimit = 1 * gb
)

// DiskFunc 返回目录所在卷的总容量和可用空间（sysinfo.DiskSpace）。
type DiskFunc func(path string) (total, free uint64, err error)

// Storage 负责按天数清理和磁盘水位保护（docs/03 §6）。只删除录像索引中登记的、录像目录下的文件。
type Storage struct {
	db   *db.DB
	root string
	disk DiskFunc
	log  *slog.Logger
	now  func() time.Time
	// OnPausedChange 在暂停状态变化后调用（引擎据此重新生成路径配置）
	OnPausedChange func(paused bool)

	mu        sync.Mutex
	paused    bool
	lastAlert Alert
	threshold uint64 // 管理员设置的阈值，0 表示自动
	limit     uint64 // 录像合计的容量上限，0 表示不限制
}

// Alert 是存储相关的提示，显示在系统状态页（并通过 WebSocket 推送，M1-S8）。
type Alert struct {
	// Level 为空表示没有提示；warning：空间不足，已提前删除旧录像；critical：已暂停录像
	Level string
	// DeletedBefore 是提前删除的录像中最晚的开始时间，即“已提前删除 X 之前的录像”
	DeletedBefore time.Time
	At            time.Time
}

func NewStorage(d *db.DB, root string, disk DiskFunc, log *slog.Logger) *Storage {
	return &Storage{db: d, root: root, disk: disk, log: log, now: time.Now}
}

// Load 读取保存的暂停状态。应在生成 MediaMTX 配置之前调用。
func (s *Storage) Load(ctx context.Context) error {
	var p bool
	if err := s.db.GetSetting(ctx, SettingStoragePaused, &p); err != nil && !errors.Is(err, db.ErrNotFound) {
		return err
	}
	var th uint64
	if err := s.db.GetSetting(ctx, SettingStorageThreshold, &th); err != nil && !errors.Is(err, db.ErrNotFound) {
		return err
	}
	var limit uint64
	if err := s.db.GetSetting(ctx, SettingStorageLimit, &limit); err != nil && !errors.Is(err, db.ErrNotFound) {
		return err
	}
	s.mu.Lock()
	s.paused = p
	s.threshold = th
	s.limit = limit
	s.mu.Unlock()
	return nil
}

// Limit 返回录像合计的容量上限，0 表示不限制。
func (s *Storage) Limit() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.limit
}

// SetLimit 保存录像合计的容量上限（字节），0 表示不限制。立即按新上限检查一次。
func (s *Storage) SetLimit(ctx context.Context, bytes uint64) error {
	if err := s.db.PutSetting(ctx, SettingStorageLimit, bytes); err != nil {
		return err
	}
	s.mu.Lock()
	s.limit = bytes
	s.mu.Unlock()
	s.CheckWatermark(ctx)
	return nil
}

// Threshold 返回管理员设置的阈值，0 表示按卷容量自动计算。
func (s *Storage) Threshold() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.threshold
}

// SetThreshold 保存阈值（字节），0 表示恢复自动。立即按新阈值检查一次水位。
func (s *Storage) SetThreshold(ctx context.Context, bytes uint64) error {
	if err := s.db.PutSetting(ctx, SettingStorageThreshold, bytes); err != nil {
		return err
	}
	s.mu.Lock()
	s.threshold = bytes
	s.mu.Unlock()
	s.CheckWatermark(ctx)
	return nil
}

// Limits 返回当前生效的触发阈值和停止删除的目标。
func (s *Storage) Limits(total uint64) (low, target uint64) {
	return Thresholds(total, s.Threshold())
}

// Paused 表示因空间不足暂停了所有摄像头的录像。
func (s *Storage) Paused() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.paused
}

// Alert 返回最近一次存储提示。
func (s *Storage) Alert() Alert {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastAlert
}

// Thresholds 返回水位保护的触发阈值和停止删除的目标（docs/03 §6.2）。
// set 是管理员设置的阈值，为 0 时自动：取卷容量 10% 和 20 GB 中较大的一个。两种情况都不超过卷容量的一半
// （小容量卷上 20 GB 可能就是全部空间）。删除到可用空间超过阈值加 5% 卷容量为止。
func Thresholds(total, set uint64) (low, target uint64) {
	low = set
	if low == 0 {
		low = max(total/10, 20*gb)
	}
	low = min(low, total/2)
	return low, low + total/20
}

// Run 定时执行清理和水位检查，直到 ctx 结束。
func (s *Storage) Run(ctx context.Context) {
	s.finishDeleting(ctx)
	s.CheckWatermark(ctx)
	s.ApplyRetention(ctx)
	ret := time.NewTicker(retentionInterval)
	defer ret.Stop()
	wm := time.NewTicker(watermarkInterval)
	defer wm.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ret.C:
			s.ApplyRetention(ctx)
		case <-wm.C:
			s.CheckWatermark(ctx)
		}
	}
}

// ApplyRetention 删除超过各摄像头保留天数的录像（docs/03 §6.1）。正在写入的文件不删除。
func (s *Storage) ApplyRetention(ctx context.Context) int {
	total := 0
	for ctx.Err() == nil {
		rows, err := s.db.Queries().ListExpiredRecordings(ctx, store.ListExpiredRecordingsParams{
			NowMs: s.now().UnixMilli(), MaxRows: deleteBatch,
		})
		if err != nil {
			s.log.Warn("retention: list", "err", err)
			break
		}
		n := 0
		for _, r := range rows {
			if s.remove(ctx, r.ID, r.Path) {
				n++
			}
		}
		total += n
		if len(rows) < deleteBatch || n == 0 {
			break
		}
	}
	if total > 0 {
		s.log.Info("retention: recordings deleted", "files", total)
	}
	// 已删除的摄像头选了同时删除录像时，删除时正在写入的文件在这里删掉（docs/03 §6.5）
	if d, err := s.purge(ctx); err != nil {
		s.log.Warn("purge deleted cameras", "err", err)
	} else if d.Files > 0 {
		s.log.Info("deleted cameras: recordings deleted", "files", d.Files, "bytes", d.Bytes)
	}
	// 移动片段按同样的天数清理（docs/03 §6.1）
	if n, err := s.db.Queries().DeleteExpiredMotionEvents(ctx, s.now().UnixMilli()); err != nil {
		s.log.Warn("retention: motion events", "err", err)
	} else if n > 0 {
		s.log.Info("retention: motion events deleted", "events", n)
	}
	return total
}

// CheckWatermark 先按容量上限清理（docs/03 §6.4），再检查录像卷的可用空间，低于阈值时从最旧的录像开始删除（§6.2）。
// 已经没有可删的录像、可用空间仍低于 2 GB（小容量卷上为阈值）时暂停录像；空间恢复到阈值以上后继续。
func (s *Storage) CheckWatermark(ctx context.Context) {
	s.applyLimits(ctx)
	total, free, err := s.disk(s.root)
	if err != nil {
		s.log.Warn("watermark: disk space", "dir", s.root, "err", err)
		return
	}
	low, target := s.Limits(total)
	exhausted := false // 已经没有可删的录像
	if free < low {
		var deletedBefore time.Time
		deleted := 0
		for free < target && ctx.Err() == nil {
			rows, err := s.db.Queries().ListOldestRecordings(ctx, deleteBatch)
			if err != nil {
				s.log.Warn("watermark: list", "err", err)
				break
			}
			if len(rows) == 0 {
				exhausted = true
				break
			}
			progress := false
			for _, r := range rows {
				if free >= target {
					break
				}
				if s.remove(ctx, r.ID, r.Path) {
					deleted++
					progress = true
					deletedBefore = time.UnixMilli(r.StartMs)
					free += uint64(max(0, r.SizeBytes)) //nolint:gosec // 已排除负数
				}
			}
			if !progress {
				exhausted = true
				break
			}
			// 以实际值为准（文件可能和其他数据共用块、或者被其他程序同时写入）
			if _, f, err := s.disk(s.root); err == nil {
				free = f
			}
		}
		if deleted > 0 {
			s.log.Warn("disk space low; oldest recordings deleted", "files", deleted, "before", deletedBefore, "free", free, "threshold", low)
			// 暂停期间保持 critical 提示（暂停前最后一个文件录完后也会被删）
			level := "warning"
			if s.Paused() {
				level = "critical"
			}
			s.setAlert(Alert{Level: level, DeletedBefore: deletedBefore, At: s.now()})
		}
	}
	// 小容量卷上阈值可能低于 2 GB，以较小的为准
	pauseBelow := min(2*gb, low)
	switch {
	case exhausted && free < pauseBelow && !s.Paused():
		s.log.Error("disk almost full and no recordings left to delete; recording paused", "free", free)
		s.setPaused(ctx, true)
		s.setAlert(Alert{Level: "critical", At: s.now()})
	case free >= low && s.Paused():
		s.log.Info("disk space recovered; recording resumed", "free", free)
		s.setPaused(ctx, false)
		s.setAlert(Alert{})
	}
}

// applyLimits 删除超出容量上限的录像：先按每个摄像头的上限，再按所有录像合计的上限，都从最旧的开始删。
// 上限是管理员主动设置的，按上限删除不算空间不足，不产生提示。正在写入的文件不删除，所以可能暂时超出一个文件的大小。
func (s *Storage) applyLimits(ctx context.Context) {
	q := s.db.Queries()
	cams, err := q.ListLimitedCameraUsage(ctx)
	if err != nil {
		s.log.Warn("limit: camera usage", "err", err)
		return
	}
	for _, c := range cams {
		over := c.Bytes - c.LimitBytes
		if over <= 0 {
			continue
		}
		n := s.trim(ctx, over, func() ([]store.ListOldestRecordingsRow, error) {
			rows, err := q.ListOldestCameraRecordings(ctx, store.ListOldestCameraRecordingsParams{CameraID: c.CameraID, MaxRows: deleteBatch})
			out := make([]store.ListOldestRecordingsRow, len(rows))
			for i, r := range rows {
				out[i] = store.ListOldestRecordingsRow(r)
			}
			return out, err
		})
		if n > 0 {
			s.log.Info("camera recordings limit reached; oldest recordings deleted", "camera", c.CameraID, "files", n, "limit", c.LimitBytes)
		}
	}
	limit := s.Limit()
	if limit == 0 {
		return
	}
	used, err := q.TotalRecordingBytes(ctx)
	if err != nil {
		s.log.Warn("limit: total usage", "err", err)
		return
	}
	if over := used - int64(min(limit, math.MaxInt64)); over > 0 { //nolint:gosec // 已限制在 int64 范围内
		n := s.trim(ctx, over, func() ([]store.ListOldestRecordingsRow, error) { return q.ListOldestRecordings(ctx, deleteBatch) })
		if n > 0 {
			s.log.Info("recordings limit reached; oldest recordings deleted", "files", n, "limit", limit)
		}
	}
}

// trim 按 list 给出的顺序删除录像，直到删掉的大小达到 over 字节，返回删除的文件数。
func (s *Storage) trim(ctx context.Context, over int64, list func() ([]store.ListOldestRecordingsRow, error)) int {
	deleted := 0
	for over > 0 && ctx.Err() == nil {
		rows, err := list()
		if err != nil {
			s.log.Warn("limit: list", "err", err)
			break
		}
		progress := false
		for _, r := range rows {
			if over <= 0 {
				break
			}
			if s.remove(ctx, r.ID, r.Path) {
				deleted++
				progress = true
				over -= max(0, r.SizeBytes)
			}
		}
		if !progress {
			break
		}
	}
	return deleted
}

func (s *Storage) setAlert(a Alert) {
	s.mu.Lock()
	s.lastAlert = a
	s.mu.Unlock()
}

func (s *Storage) setPaused(ctx context.Context, p bool) {
	if err := s.db.PutSetting(ctx, SettingStoragePaused, p); err != nil {
		s.log.Warn("save storage paused state", "err", err)
	}
	s.mu.Lock()
	s.paused = p
	cb := s.OnPausedChange
	s.mu.Unlock()
	if cb != nil {
		cb(p)
	}
}

// remove 按“标记 deleting → 删文件 → 删记录”的顺序删除一个录像（docs/03 §6.1）。中途退出由 finishDeleting 收尾。
func (s *Storage) remove(ctx context.Context, id int64, rel string) bool {
	p, ok := s.path(rel)
	if !ok {
		s.log.Warn("recording path outside the recordings directory; not deleted", "path", rel)
		return false
	}
	n, err := s.db.Queries().MarkRecordingDeleting(ctx, store.MarkRecordingDeletingParams{UpdatedAt: s.now().UnixMilli(), ID: id})
	if err != nil || n == 0 {
		return false
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		s.log.Warn("delete recording", "file", rel, "err", err)
		return false // 留在 deleting 状态，下次启动时重试
	}
	_ = os.Remove(filepath.Dir(p)) // 当天的目录空了就删掉，非空时失败，忽略
	if err := s.db.Queries().DeleteRecording(ctx, id); err != nil {
		s.log.Warn("delete recording row", "file", rel, "err", err)
	}
	return true
}

// finishDeleting 处理上次没删完的录像（状态为 deleting）。
func (s *Storage) finishDeleting(ctx context.Context) {
	rows, err := s.db.Queries().ListDeletingRecordings(ctx)
	if err != nil {
		s.log.Warn("list deleting recordings", "err", err)
		return
	}
	for _, r := range rows {
		if p, ok := s.path(r.Path); ok {
			if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
				s.log.Warn("delete recording", "file", r.Path, "err", err)
				continue
			}
		}
		if err := s.db.Queries().DeleteRecording(ctx, r.ID); err != nil {
			s.log.Warn("delete recording row", "file", r.Path, "err", err)
		}
	}
}

// path 把索引中的相对路径换成录像目录下的绝对路径，防止删到录像目录之外。
func (s *Storage) path(rel string) (string, bool) {
	if _, _, err := ParseName(rel); err != nil {
		return "", false
	}
	return filepath.Join(s.root, filepath.FromSlash(rel)), true
}

// Usage 是一个摄像头的录像用量（docs/03 §6.3）。
type Usage struct {
	CameraID    int64
	Bytes       int64
	Oldest      time.Time
	BitrateKbps int // 近 24 小时的平均码率
}

// Usage 统计每个摄像头的已用空间和近 24 小时的平均码率。
func (s *Storage) Usage(ctx context.Context) (map[int64]Usage, error) {
	rows, err := s.db.Queries().RecordingUsage(ctx, s.now().Add(-24*time.Hour).UnixMilli())
	if err != nil {
		return nil, err
	}
	out := make(map[int64]Usage, len(rows))
	for _, r := range rows {
		u := Usage{CameraID: r.CameraID, Bytes: r.Bytes, Oldest: time.UnixMilli(r.OldestMs)}
		if r.RecentMs > 0 {
			u.BitrateKbps = int(r.RecentBytes * 8 / r.RecentMs) // 字节/毫秒 × 8 = kbps
		}
		out[r.CameraID] = u
	}
	return out, nil
}
