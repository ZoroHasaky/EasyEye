package recording

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"easyeye/internal/db/store"
)

func TestThresholds(t *testing.T) {
	for _, c := range []struct{ total, set, low, target uint64 }{
		{4000 * gb, 0, 400 * gb, 600 * gb},    // 10% 大于 20 GB
		{100 * gb, 0, 20 * gb, 25 * gb},       // 20 GB 大于 10%
		{16 * gb, 0, 8 * gb, 8*gb + 16*gb/20}, // 小卷：不超过一半
		{100 * gb, 5 * gb, 5 * gb, 10 * gb},   // 管理员设置的阈值
		{4000 * gb, 50 * gb, 50 * gb, 250 * gb},
		{16 * gb, 12 * gb, 8 * gb, 8*gb + 16*gb/20}, // 设置的值也不超过一半
	} {
		low, target := Thresholds(c.total, c.set)
		if low != c.low || target != c.target {
			t.Errorf("Thresholds(%d GB, %d GB) = %d, %d; want %d, %d", c.total/gb, c.set/gb, low/gb, target/gb, c.low/gb, c.target/gb)
		}
	}
}

type fakeDisk struct {
	total, free uint64
	root        string
}

// free 按录像目录中现有文件的大小计算：每个文件 1 GB（测试中实际很小）。
func (d *fakeDisk) space(string) (uint64, uint64, error) {
	var used uint64
	_ = filepath.WalkDir(d.root, func(p string, e os.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			used += gb
		}
		return nil
	})
	return d.total, d.free - min(d.free, used), nil
}

// addRec 在录像目录中写一个文件并登记为 complete，开始时间为 now 之前 ageHours 小时，时长 15 分钟。
func (e *env) addRec(t *testing.T, ageHours int, status string) string {
	t.Helper()
	return e.addCamRec(t, 1, ageHours, status)
}

// addCamRec 同 addRec，录像属于摄像头 cam。
func (e *env) addCamRec(t *testing.T, cam int64, ageHours int, status string) string {
	t.Helper()
	start := e.now.Add(-time.Duration(ageHours) * time.Hour)
	rel := fmt.Sprintf("cam_%d_main/", cam) + start.In(time.FixedZone("", 8*3600)).Format("2006-01-02/15-04-05") + "-000000_+0800.mp4"
	p := filepath.Join(e.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Queries().CreateRecording(context.Background(), store.CreateRecordingParams{
		CameraID: cam, Path: rel, StartMs: start.UnixMilli(), EndMs: start.Add(15 * time.Minute).UnixMilli(),
		SizeBytes: gb, Status: status, CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	return rel
}

func (e *env) exists(rel string) bool {
	_, err := os.Stat(filepath.Join(e.root, filepath.FromSlash(rel)))
	return err == nil
}

func (e *env) storage(d *fakeDisk) *Storage {
	s := NewStorage(e.db, e.root, d.space, quiet)
	s.now = func() time.Time { return e.now }
	return s
}

func TestRetention(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	// 摄像头保留 7 天
	old := e.addRec(t, 8*24, StatusComplete)
	damaged := e.addRec(t, 9*24, StatusDamaged)
	keep := e.addRec(t, 6*24, StatusComplete)
	live := e.addRec(t, 10*24, StatusRecording) // 正在写入的不删
	// 不在索引中的文件（例如用户自己放的）不删
	other := filepath.Join(e.root, "cam_1_main", "notes.txt")
	_ = os.WriteFile(other, []byte("x"), 0o644)

	s := e.storage(&fakeDisk{total: 1000 * gb, free: 1000 * gb, root: e.root})
	if n := s.ApplyRetention(ctx); n != 2 {
		t.Fatalf("deleted %d, want 2", n)
	}
	if e.exists(old) || e.exists(damaged) || !e.exists(keep) || !e.exists(live) {
		t.Fatal("wrong files deleted")
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal("a file not in the index was deleted")
	}
	if _, err := e.db.Queries().GetRecordingByPath(ctx, old); err == nil {
		t.Fatal("index row of a deleted file kept")
	}
}

func TestRetentionDeletesMotionEvents(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	q := e.db.Queries()
	add := func(ageHours int, open bool) {
		start := e.now.Add(-time.Duration(ageHours) * time.Hour).UnixMilli()
		id, err := q.CreateMotionEvent(ctx, store.CreateMotionEventParams{CameraID: 1, StartMs: start, PeakScore: 0.1})
		if err != nil {
			t.Fatal(err)
		}
		if !open {
			_ = q.FinishMotionEvent(ctx, store.FinishMotionEventParams{EndMs: sql.NullInt64{Int64: start + 5000, Valid: true}, PeakScore: 0.1, ID: id})
		}
	}
	add(8*24, false) // 超过 7 天，删除
	add(9*24, true)  // 还没结束的不删
	add(6*24, false)
	e.storage(&fakeDisk{total: 1000 * gb, free: 1000 * gb, root: e.root}).ApplyRetention(ctx)
	left, err := q.ListMotionEvents(ctx, store.ListMotionEventsParams{CameraID: 1, FromMs: 0, ToMs: e.now.UnixMilli()})
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 2 {
		t.Fatalf("%d events left, want 2", len(left))
	}
}

func TestWatermark(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	var rels []string
	for h := 10; h >= 1; h-- {
		rels = append(rels, e.addRec(t, h, StatusComplete)) // rels[0] 最旧
	}
	// 100 GB 的卷，阈值 20 GB，目标 25 GB；除录像外可用 22 GB，10 个录像各 1 GB，可用 12 GB
	d := &fakeDisk{total: 100 * gb, free: 22 * gb, root: e.root}
	s := e.storage(d)
	var pausedCalls []bool
	s.OnPausedChange = func(p bool) { pausedCalls = append(pausedCalls, p) }
	s.CheckWatermark(ctx)
	// 删到可用 25 GB 以上：需要删 3 个以上（22 - 10 + 删掉的 = 25 → 删 13 个，但只有 10 个）
	for _, r := range rels {
		if e.exists(r) {
			t.Fatalf("%s should be deleted (not enough space even after deleting all)", r)
		}
	}
	if a := s.Alert(); a.Level != "warning" || a.DeletedBefore.IsZero() {
		t.Fatalf("alert %+v", a)
	}
	if s.Paused() {
		t.Fatal("paused while free is above 2 GB")
	}

	// 空间几乎用完，没有可删的录像：暂停；空间恢复后继续
	d.free = 1 * gb
	s.CheckWatermark(ctx)
	if !s.Paused() || s.Alert().Level != "critical" {
		t.Fatalf("not paused: %+v", s.Alert())
	}
	var saved bool
	if err := e.db.GetSetting(ctx, SettingStoragePaused, &saved); err != nil || !saved {
		t.Fatal("paused state not saved")
	}
	s2 := e.storage(d)
	if err := s2.Load(ctx); err != nil || !s2.Paused() {
		t.Fatal("paused state not loaded")
	}
	// 暂停后又删了一个文件（暂停前正在录的那个录完了）：提示仍是 critical
	e.addRec(t, 1, StatusComplete)
	s.CheckWatermark(ctx)
	if !s.Paused() || s.Alert().Level != "critical" {
		t.Fatalf("alert downgraded while paused: %+v", s.Alert())
	}
	d.free = 30 * gb
	s.CheckWatermark(ctx)
	if s.Paused() || s.Alert().Level != "" {
		t.Fatal("not resumed")
	}
	if len(pausedCalls) != 2 || !pausedCalls[0] || pausedCalls[1] {
		t.Fatalf("OnPausedChange calls %v", pausedCalls)
	}
}

// 还有可删的录像时不暂停，即使可用空间低于 2 GB（小容量卷）
func TestWatermarkConfiguredThreshold(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	rels := []string{e.addRec(t, 3, StatusComplete), e.addRec(t, 2, StatusComplete)}
	// 100 GB 的卷可用 12 GB：自动阈值 20 GB 会删除；改成 5 GB 后不删
	d := &fakeDisk{total: 100 * gb, free: 14 * gb, root: e.root}
	s := e.storage(d)
	if err := s.SetThreshold(ctx, 5*gb); err != nil {
		t.Fatal(err)
	}
	if !e.exists(rels[0]) || !e.exists(rels[1]) || s.Alert().Level != "" {
		t.Fatal("deleted recordings although free space is above the configured threshold")
	}
	// 保存在数据库中，重启后仍然有效
	s2 := e.storage(d)
	if err := s2.Load(ctx); err != nil || s2.Threshold() != 5*gb {
		t.Fatalf("threshold not loaded: %d %v", s2.Threshold(), err)
	}
	// 恢复自动：立即按 20 GB 检查，删到 25 GB（只有 2 个录像，全部删掉）
	if err := s.SetThreshold(ctx, 0); err != nil {
		t.Fatal(err)
	}
	if e.exists(rels[0]) || e.exists(rels[1]) || s.Alert().Level != "warning" {
		t.Fatalf("automatic threshold not applied: %+v", s.Alert())
	}
}

func TestWatermarkSmallVolumeDoesNotPauseEarly(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for h := 3; h >= 1; h-- {
		e.addRec(t, h, StatusComplete)
	}
	// 3 GB 的卷：阈值 1.5 GB，目标 1.65 GB；除录像外可用 1.8 GB，3 个录像各 1 GB，可用 0（按 0 计）
	d := &fakeDisk{total: 3 * gb, free: 3 * gb, root: e.root}
	s := e.storage(d)
	s.CheckWatermark(ctx)
	if s.Paused() {
		t.Fatal("paused although recordings could be deleted")
	}
	if _, free, _ := d.space(""); free < gb {
		t.Fatalf("free %d after watermark", free)
	}
}

func TestWatermarkDeletesOldestFirst(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	var rels []string
	for h := 10; h >= 1; h-- {
		rels = append(rels, e.addRec(t, h, StatusComplete))
	}
	// 可用 = 28 - 10 = 18 GB，阈值 20：删到 25 GB 需要删 7 个
	s := e.storage(&fakeDisk{total: 100 * gb, free: 28 * gb, root: e.root})
	s.CheckWatermark(ctx)
	for i, r := range rels {
		if e.exists(r) != (i >= 7) {
			t.Fatalf("file %d (age %dh): exists=%v", i, 10-i, e.exists(r))
		}
	}
}

func TestFinishDeletingAndUsage(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	rel := e.addRec(t, 2, StatusComplete)
	e.addRec(t, 1, StatusComplete)
	row := e.row(t, rel)
	if _, err := e.db.Queries().MarkRecordingDeleting(ctx, store.MarkRecordingDeletingParams{UpdatedAt: 1, ID: row.ID}); err != nil {
		t.Fatal(err)
	}
	s := e.storage(&fakeDisk{total: 1000 * gb, free: 1000 * gb, root: e.root})
	u, err := s.Usage(ctx)
	if err != nil || u[1].Bytes != gb {
		t.Fatalf("usage while deleting: %+v %v", u, err)
	}
	s.finishDeleting(ctx)
	if e.exists(rel) {
		t.Fatal("file in deleting state not removed")
	}
	u, err = s.Usage(ctx)
	// 1 GB / 15 分钟 ≈ 9544 kbps
	if err != nil || u[1].Bytes != gb || u[1].BitrateKbps < 9000 || u[1].BitrateKbps > 10000 {
		t.Fatalf("usage %+v %v", u, err)
	}
}

// 容量上限：先按摄像头自己的上限删它最旧的录像，再按录像合计的上限删所有摄像头中最旧的；不产生空间不足的提示
func TestRecordingsLimits(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	q := e.db.Queries()
	cam2, err := q.CreateCamera(ctx, store.CreateCameraParams{
		Name: "院子", MainUrl: "rtsp://192.168.1.65/1", RetentionDays: 7, RecordingsLimitBytes: 2 * gb,
		MotionSensitivity: 5, StreamInfo: "{}", CreatedAt: 1, UpdatedAt: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	var cam1, cam2Recs []string
	for h := 10; h >= 1; h-- {
		cam1 = append(cam1, e.addRec(t, h, StatusComplete)) // 最旧的在前
		cam2Recs = append(cam2Recs, e.addCamRec(t, cam2, h, StatusComplete))
	}
	// 卷很空，不会触发水位
	d := &fakeDisk{total: 1000 * gb, free: 1000 * gb, root: e.root}
	s := e.storage(d)
	s.CheckWatermark(ctx)
	for i, r := range cam2Recs {
		if e.exists(r) != (i >= 8) {
			t.Fatalf("camera 2 file %d: exists=%v (limit 2 GB keeps the newest 2)", i, e.exists(r))
		}
	}
	for _, r := range cam1 {
		if !e.exists(r) {
			t.Fatal("camera 1 has no limit, nothing should be deleted")
		}
	}

	// 合计上限 7 GB：现在共 12 GB，删掉最旧的 5 个（都是摄像头 1 的，摄像头 2 剩下的更新）
	if err := s.SetLimit(ctx, 7*gb); err != nil {
		t.Fatal(err)
	}
	for i, r := range cam1 {
		if e.exists(r) != (i >= 5) {
			t.Fatalf("camera 1 file %d: exists=%v after total limit", i, e.exists(r))
		}
	}
	if !e.exists(cam2Recs[8]) || !e.exists(cam2Recs[9]) {
		t.Fatal("newer camera 2 recordings deleted")
	}
	if s.Alert().Level != "" || s.Paused() {
		t.Fatalf("limit is not a low-space condition: %+v", s.Alert())
	}
	// 保存在数据库中
	s2 := e.storage(d)
	if err := s2.Load(ctx); err != nil || s2.Limit() != 7*gb {
		t.Fatalf("limit not loaded: %d %v", s2.Limit(), err)
	}
	// 正在写入的文件不删
	rec := e.addRec(t, 0, StatusRecording)
	if err := s.SetLimit(ctx, 1*gb); err != nil {
		t.Fatal(err)
	}
	if !e.exists(rec) {
		t.Fatal("file being written deleted")
	}
}
