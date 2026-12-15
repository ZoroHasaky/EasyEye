package recording

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"easyeye/internal/db/store"
)

// addFile 在录像目录中写一个文件并登记到索引，时间为 [start, end]。
func (e *env) addFile(t *testing.T, cam int64, start, end time.Time, status string) store.RecordingSegment {
	t.Helper()
	rel := fmt.Sprintf("cam_%d_main/", cam) + start.In(time.FixedZone("", 8*3600)).Format("2006-01-02/15-04-05") + "-000000_+0800.mp4"
	p := filepath.Join(e.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Queries().CreateRecording(context.Background(), store.CreateRecordingParams{
		CameraID: cam, Path: rel, StartMs: start.UnixMilli(), EndMs: end.UnixMilli(),
		SizeBytes: gb, Status: status, CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	return e.row(t, rel)
}

// addMotion 登记一个移动片段，end 为零值表示还在进行中。
func (e *env) addMotion(t *testing.T, cam int64, start, end time.Time) int64 {
	t.Helper()
	ctx := context.Background()
	id, err := e.db.Queries().CreateMotionEvent(ctx, store.CreateMotionEventParams{CameraID: cam, StartMs: start.UnixMilli(), PeakScore: 0.1})
	if err != nil {
		t.Fatal(err)
	}
	if !end.IsZero() {
		if err := e.db.Queries().FinishMotionEvent(ctx, store.FinishMotionEventParams{
			EndMs: sql.NullInt64{Int64: end.UnixMilli(), Valid: true}, PeakScore: 0.1, ID: id,
		}); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

// motionEvents 返回摄像头的全部移动片段，按 ID 索引。
func (e *env) motionEvents(t *testing.T, cam int64) map[int64]store.MotionEvent {
	t.Helper()
	rows, err := e.db.Queries().ListMotionEvents(context.Background(), store.ListMotionEventsParams{CameraID: cam, FromMs: 0, ToMs: 1 << 62})
	if err != nil {
		t.Fatal(err)
	}
	out := map[int64]store.MotionEvent{}
	for _, r := range rows {
		out[r.ID] = r
	}
	return out
}

func (e *env) addCamera(t *testing.T, name string) int64 {
	t.Helper()
	id, err := e.db.Queries().CreateCamera(context.Background(), store.CreateCameraParams{
		Name: name, MainUrl: "rtsp://192.168.1.65/1", RetentionDays: 7, MotionSensitivity: 5, StreamInfo: "{}", CreatedAt: 1, UpdatedAt: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (e *env) deleteCamera(t *testing.T, id int64, purge int64) {
	t.Helper()
	if n, err := e.db.Queries().DeleteCamera(context.Background(), store.DeleteCameraParams{
		DeletedAt: sql.NullInt64{Int64: 1, Valid: true}, PurgeRecordings: purge, UpdatedAt: 1, ID: id,
	}); err != nil || n != 1 {
		t.Fatalf("delete camera %d: %d %v", id, n, err)
	}
}

func (e *env) gone(t *testing.T, r store.RecordingSegment) bool {
	t.Helper()
	_, err := e.db.Queries().GetRecording(context.Background(), r.ID)
	return !e.exists(r.Path) && err != nil
}

func TestDeleteFiles(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	cam2 := e.addCamera(t, "院子")
	at := func(h, m int) time.Time { return time.Date(2026, 12, 11, h, m, 0, 0, time.UTC) }
	done := e.addFile(t, 1, at(8, 0), at(8, 15), StatusComplete)
	damaged := e.addFile(t, 1, at(8, 15), at(8, 30), StatusDamaged)
	kept := e.addFile(t, 1, at(8, 30), at(8, 45), StatusComplete)
	live := e.addFile(t, 1, at(11, 50), at(12, 0), StatusRecording)
	other := e.addFile(t, cam2, at(8, 0), at(8, 15), StatusComplete)

	s := e.storage(&fakeDisk{total: 1000 * gb, free: 1000 * gb, root: e.root})
	// 重复的 ID 只算一次；正在写入的、别的摄像头的、不存在的不删
	d, err := s.DeleteFiles(ctx, 1, []int64{damaged.ID, done.ID, live.ID, other.ID, 9999, done.ID})
	if err != nil {
		t.Fatal(err)
	}
	if d.Files != 2 || d.Bytes != 2*gb || d.Skipped != 3 {
		t.Fatalf("result %+v", d)
	}
	if !e.gone(t, done) || !e.gone(t, damaged) {
		t.Fatal("selected files not deleted")
	}
	for _, r := range []store.RecordingSegment{kept, live, other} {
		if !e.exists(r.Path) {
			t.Fatalf("%s deleted", r.Path)
		}
	}
	// 再删一次：都已经不存在
	if d, err := s.DeleteFiles(ctx, 1, []int64{done.ID}); err != nil || d.Files != 0 || d.Skipped != 1 {
		t.Fatalf("delete again: %+v %v", d, err)
	}
}

// 落在被删录像时间内的移动片段删除，跨过边界的截掉被删的部分，两头都超出的拆成两段（docs/03 §6.5）
func TestDeleteFilesTrimsMotion(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	cam2 := e.addCamera(t, "院子")
	at := func(h, m, s int) time.Time { return time.Date(2026, 12, 11, h, m, s, 0, time.UTC) }
	// 前两个文件间隔 1 秒，按一段处理；第三个保留
	f1 := e.addFile(t, 1, at(10, 0, 0), at(10, 15, 0), StatusComplete)
	f2 := e.addFile(t, 1, at(10, 15, 1), at(10, 30, 0), StatusComplete)
	e.addFile(t, 1, at(11, 0, 0), at(11, 15, 0), StatusComplete)

	inside := e.addMotion(t, 1, at(10, 5, 0), at(10, 6, 0))
	acrossGap := e.addMotion(t, 1, at(10, 14, 59), at(10, 15, 30))
	beforeStart := e.addMotion(t, 1, at(9, 58, 0), at(10, 2, 0))
	afterEnd := e.addMotion(t, 1, at(10, 29, 0), at(10, 31, 0))
	ongoing := e.addMotion(t, 1, at(10, 20, 0), time.Time{})
	covering := e.addMotion(t, 1, at(9, 0, 0), at(12, 0, 0))
	coveringOngoing := e.addMotion(t, 1, at(9, 30, 0), time.Time{})
	keptFile := e.addMotion(t, 1, at(11, 5, 0), at(11, 6, 0))
	otherCam := e.addMotion(t, cam2, at(10, 5, 0), at(10, 6, 0))

	s := e.storage(&fakeDisk{total: 1000 * gb, free: 1000 * gb, root: e.root})
	if d, err := s.DeleteFiles(ctx, 1, []int64{f2.ID, f1.ID}); err != nil || d.Files != 2 {
		t.Fatalf("delete: %+v %v", d, err)
	}
	ev := e.motionEvents(t, 1)
	if _, ok := ev[inside]; ok {
		t.Error("event inside the deleted recordings kept")
	}
	if _, ok := ev[acrossGap]; ok {
		t.Error("event across the gap between two deleted files kept")
	}
	ms := func(t time.Time) int64 { return t.UnixMilli() }
	if m := ev[beforeStart]; m.StartMs != ms(at(9, 58, 0)) || m.EndMs.Int64 != ms(at(10, 0, 0)) {
		t.Errorf("event crossing the start: %+v", m)
	}
	if m := ev[afterEnd]; m.StartMs != ms(at(10, 30, 0)) || m.EndMs.Int64 != ms(at(10, 31, 0)) {
		t.Errorf("event crossing the end: %+v", m)
	}
	if m := ev[ongoing]; m.StartMs != ms(at(10, 30, 0)) || m.EndMs.Valid {
		t.Errorf("ongoing event: %+v", m)
	}
	// 两头都超出的：原来的 ID 留给后一段（进行中的片段之后还要按 ID 更新），前一段是新的片段
	if m := ev[covering]; m.StartMs != ms(at(10, 30, 0)) || m.EndMs.Int64 != ms(at(12, 0, 0)) {
		t.Errorf("event covering the whole span, after part: %+v", m)
	}
	if m := ev[coveringOngoing]; m.StartMs != ms(at(10, 30, 0)) || m.EndMs.Valid {
		t.Errorf("ongoing event covering the whole span, after part: %+v", m)
	}
	var heads []string
	for id, m := range ev {
		if id > otherCam && m.EndMs.Int64 == ms(at(10, 0, 0)) {
			heads = append(heads, time.UnixMilli(m.StartMs).UTC().Format("15:04"))
		}
	}
	slices.Sort(heads)
	if !slices.Equal(heads, []string{"09:00", "09:30"}) {
		t.Errorf("parts before the deleted span: %v", heads)
	}
	if _, ok := ev[keptFile]; !ok {
		t.Error("event in a kept recording deleted")
	}
	if _, ok := e.motionEvents(t, cam2)[otherCam]; !ok {
		t.Error("event of another camera deleted")
	}
}

func TestClearCameras(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	cam2 := e.addCamera(t, "院子")
	gone := e.addCamera(t, "车库")
	var cam1 []store.RecordingSegment
	for h := 5; h >= 2; h-- {
		cam1 = append(cam1, e.addFile(t, 1, e.now.Add(-time.Duration(h)*time.Hour), e.now.Add(-time.Duration(h)*time.Hour+15*time.Minute), StatusComplete))
	}
	live := e.addFile(t, 1, e.now.Add(-5*time.Minute), e.now, StatusRecording)
	cam2Rec := e.addFile(t, cam2, e.now.Add(-time.Hour), e.now.Add(-45*time.Minute), StatusComplete)
	goneRec := e.addFile(t, gone, e.now.Add(-time.Hour), e.now.Add(-45*time.Minute), StatusComplete)
	m1 := e.addMotion(t, 1, e.now.Add(-5*time.Hour+time.Minute), e.now.Add(-5*time.Hour+2*time.Minute))
	mGone := e.addMotion(t, gone, e.now.Add(-time.Hour+time.Minute), e.now.Add(-time.Hour+2*time.Minute))
	e.deleteCamera(t, gone, 0)

	s := e.storage(&fakeDisk{total: 1000 * gb, free: 1000 * gb, root: e.root})
	d, err := s.ClearCameras(ctx, []int64{1}, false)
	if err != nil || d.Files != 4 || d.Bytes != 4*gb || d.Skipped != 1 {
		t.Fatalf("clear camera 1: %+v %v", d, err)
	}
	for _, r := range cam1 {
		if !e.gone(t, r) {
			t.Fatalf("%s kept", r.Path)
		}
	}
	if !e.exists(live.Path) || !e.exists(cam2Rec.Path) || !e.exists(goneRec.Path) {
		t.Fatal("deleted more than camera 1's finished recordings")
	}
	if _, ok := e.motionEvents(t, 1)[m1]; ok {
		t.Error("motion event of a cleared recording kept")
	}

	// 已删除的摄像头留下的录像和移动片段
	d, err = s.ClearCameras(ctx, nil, true)
	if err != nil || d.Files != 1 || d.Skipped != 0 {
		t.Fatalf("clear deleted cameras: %+v %v", d, err)
	}
	if !e.gone(t, goneRec) || !e.exists(cam2Rec.Path) {
		t.Fatal("wrong files deleted for deleted cameras")
	}
	if _, ok := e.motionEvents(t, gone)[mGone]; ok {
		t.Error("motion event of a deleted camera kept")
	}
}

// 删除摄像头时选了同时删除录像：当时正在写入的文件录完后，在下一次清理中删除
func TestPurgeDeletedCamera(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	q := e.db.Queries()
	keep := e.addCamera(t, "院子")
	kept := e.addFile(t, keep, e.now.Add(-2*time.Hour), e.now.Add(-105*time.Minute), StatusComplete)
	e.deleteCamera(t, keep, 0) // 删除时保留了录像

	cam := e.addCamera(t, "车库")
	done := e.addFile(t, cam, e.now.Add(-time.Hour), e.now.Add(-45*time.Minute), StatusComplete)
	live := e.addFile(t, cam, e.now.Add(-5*time.Minute), e.now, StatusRecording)
	e.deleteCamera(t, cam, 1)

	s := e.storage(&fakeDisk{total: 1000 * gb, free: 1000 * gb, root: e.root})
	if d, err := s.PurgeDeleted(ctx); err != nil || d.Files != 1 {
		t.Fatalf("purge: %+v %v", d, err)
	}
	if !e.gone(t, done) || !e.exists(live.Path) || !e.exists(kept.Path) {
		t.Fatal("purge deleted the wrong files")
	}
	// 引擎停掉这个摄像头后文件录完
	if err := q.FinishRecording(ctx, store.FinishRecordingParams{EndMs: e.now.UnixMilli(), SizeBytes: gb, Status: StatusComplete, UpdatedAt: 2, ID: live.ID}); err != nil {
		t.Fatal(err)
	}
	s.ApplyRetention(ctx)
	if !e.gone(t, live) {
		t.Fatal("file finished after the camera was deleted not purged")
	}
	if !e.exists(kept.Path) {
		t.Fatal("recordings of a camera deleted without its recordings purged")
	}
}

// 删除后立即检查空间：因空间不足暂停的录像马上恢复
func TestDeleteResumesRecording(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for h := 10; h >= 1; h-- {
		e.addRec(t, h, StatusComplete)
	}
	// 100 GB 的卷，阈值 20 GB；10 个录像各 1 GB，可用 15 GB
	s := e.storage(&fakeDisk{total: 100 * gb, free: 25 * gb, root: e.root})
	s.setPaused(ctx, true)
	if d, err := s.ClearCameras(ctx, []int64{1}, false); err != nil || d.Files != 10 {
		t.Fatalf("clear: %+v %v", d, err)
	}
	if s.Paused() {
		t.Fatal("recording still paused after freeing space")
	}
}
