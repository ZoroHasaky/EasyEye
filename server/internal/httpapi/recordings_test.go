package httpapi

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"easyeye/internal/db/store"
	"easyeye/internal/recording"
)

// 手动删除录像（docs/03 §6.5）：列出录像文件、按 ID 删除、清空摄像头、删除摄像头时一并删除、删除已删除摄像头留下的录像
func TestDeleteRecordings(t *testing.T) {
	ts := newTestServer(t)
	ts.setup(t)
	admin := ts.bearer(t, "admin")
	for _, name := range []string{"门口", "院子", "车库"} {
		if rec := ts.do(t, req{method: http.MethodPost, path: "/api/v1/cameras", header: admin,
			body: CameraInput{Name: ptr(name), MainUrl: ptr("rtsp://192.168.1.64/stream1")}}); rec.Code != http.StatusCreated {
			t.Fatalf("create camera: %d %s", rec.Code, rec.Body)
		}
	}
	ctx := context.Background()
	st := recording.NewStorage(ts.s.db, ts.s.recordingsDir, func(string) (uint64, uint64, error) { return 1000 << 30, 1000 << 30, nil }, quiet)
	ts.s.storage = st
	cst := time.FixedZone("CST", 8*3600)
	at := func(day, h, m int) time.Time { return time.Date(2026, 12, day, h, m, 0, 0, cst) }
	paths := map[int64]string{}
	add := func(cam int64, start, end time.Time, status string) int64 {
		t.Helper()
		rel := fmt.Sprintf("cam_%d_main/%s-000000_+0800.mp4", cam, start.Format("2006-01-02/15-04-05"))
		p := filepath.Join(ts.s.recordingsDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		id, err := ts.s.db.Queries().CreateRecording(ctx, store.CreateRecordingParams{
			CameraID: cam, Path: rel, StartMs: start.UnixMilli(), EndMs: end.UnixMilli(), SizeBytes: 100, Status: status, CreatedAt: 1, UpdatedAt: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		paths[id] = p
		return id
	}
	exists := func(id int64) bool {
		_, err := os.Stat(paths[id])
		return err == nil
	}
	prev := add(1, at(11, 23, 50), at(12, 0, 5), "complete") // 跨过零点
	a := add(1, at(12, 8, 0), at(12, 8, 15), "complete")
	b := add(1, at(12, 8, 15), at(12, 8, 30), "damaged")
	live := add(1, at(12, 23, 50), at(12, 23, 50), "recording") // 刚开始写，还没有时长
	cam2a := add(2, at(12, 9, 0), at(12, 9, 15), "complete")
	cam2live := add(2, at(12, 9, 15), at(12, 9, 20), "recording")
	cam3a := add(3, at(12, 10, 0), at(12, 10, 15), "complete")

	const day = "from=2026-12-12T00:00:00%2B08:00&to=2026-12-13T00:00:00%2B08:00"
	list := func() []RecordingFile {
		t.Helper()
		rec := ts.do(t, req{method: http.MethodGet, header: admin, path: "/api/v1/cameras/1/recordings?" + day})
		if rec.Code != http.StatusOK {
			t.Fatalf("list: %d %s", rec.Code, rec.Body)
		}
		return decode[[]RecordingFile](t, rec)
	}
	files := list()
	if len(files) != 4 || files[0].Id != prev || files[1].Id != a || files[2].Id != b || files[3].Id != live ||
		files[1].Status != Complete || files[2].Status != Damaged || files[3].Status != Recording || files[1].SizeBytes != 100 {
		t.Fatalf("files %+v", files)
	}
	if !files[0].Start.Equal(at(11, 23, 50)) || !files[1].End.Equal(at(12, 8, 15)) {
		t.Errorf("times should not be clipped: %+v", files[:2])
	}
	if _, off := files[1].Start.Zone(); off != 8*3600 {
		t.Errorf("times should use the offset of from: %v", files[1].Start)
	}
	for path, want := range map[string]int{
		"/api/v1/cameras/1/recordings?from=2026-12-10T00:00:00Z&to=2026-12-13T00:00:00Z": http.StatusBadRequest,
		"/api/v1/cameras/1/recordings?from=2026-12-13T00:00:00Z&to=2026-12-12T00:00:00Z": http.StatusBadRequest,
		"/api/v1/cameras/9/recordings?" + day:                                            http.StatusNotFound,
	} {
		if rec := ts.do(t, req{method: http.MethodGet, header: admin, path: path}); rec.Code != want {
			t.Errorf("%s: %d, want %d", path, rec.Code, want)
		}
	}

	// 按 ID 删除：正在写入的、别的摄像头的、不存在的不删
	del := func(cam int64, ids []int64) (int, RecordingDeleteResult) {
		t.Helper()
		rec := ts.do(t, req{method: http.MethodPost, header: admin, path: fmt.Sprintf("/api/v1/cameras/%d/recordings/delete", cam),
			body: RecordingDeleteInput{Ids: ids}})
		if rec.Code != http.StatusOK {
			return rec.Code, RecordingDeleteResult{}
		}
		return rec.Code, decode[RecordingDeleteResult](t, rec)
	}
	if code, r := del(1, []int64{a, live, cam2a, 999}); code != http.StatusOK || r.Files != 1 || r.Bytes != 100 || r.Skipped != 3 {
		t.Fatalf("delete: %d %+v", code, r)
	}
	if exists(a) || !exists(live) || !exists(cam2a) {
		t.Fatal("wrong files deleted")
	}
	if files := list(); len(files) != 3 || files[1].Id != b {
		t.Fatalf("files after delete %+v", files)
	}
	tooMany := make([]int64, 501)
	for i := range tooMany {
		tooMany[i] = int64(i + 1)
	}
	for _, c := range []struct {
		cam  int64
		ids  []int64
		want int
	}{{1, []int64{}, http.StatusBadRequest}, {1, tooMany, http.StatusBadRequest}, {9, []int64{b}, http.StatusNotFound}} {
		if code, _ := del(c.cam, c.ids); code != c.want {
			t.Errorf("delete camera %d, %d ids: %d, want %d", c.cam, len(c.ids), code, c.want)
		}
	}

	// 清空摄像头：有不存在的摄像头时什么都不删
	clear := func(body RecordingClearInput) (int, RecordingDeleteResult) {
		t.Helper()
		rec := ts.do(t, req{method: http.MethodPost, header: admin, path: "/api/v1/recordings/clear", body: body})
		if rec.Code != http.StatusOK {
			return rec.Code, RecordingDeleteResult{}
		}
		return rec.Code, decode[RecordingDeleteResult](t, rec)
	}
	if code, _ := clear(RecordingClearInput{}); code != http.StatusBadRequest {
		t.Errorf("clear nothing: %d", code)
	}
	if code, _ := clear(RecordingClearInput{CameraIds: &[]int64{1, 99}}); code != http.StatusNotFound || !exists(prev) || !exists(b) {
		t.Fatalf("clear with an unknown camera: %d", code)
	}
	if code, r := clear(RecordingClearInput{CameraIds: &[]int64{1, 1}}); code != http.StatusOK || r.Files != 2 || r.Skipped != 1 {
		t.Fatalf("clear camera 1: %d %+v", code, r)
	}
	if exists(prev) || exists(b) || !exists(live) || !exists(cam2a) {
		t.Fatal("clear deleted the wrong files")
	}

	// 删除摄像头时同时删除录像：当时正在写入的文件录完后，在下一次清理中删除
	if rec := ts.do(t, req{method: http.MethodDelete, header: admin, path: "/api/v1/cameras/2?deleteRecordings=true"}); rec.Code != http.StatusNoContent {
		t.Fatalf("delete camera 2: %d %s", rec.Code, rec.Body)
	}
	if exists(cam2a) || !exists(cam2live) {
		t.Fatal("recordings of the deleted camera")
	}
	if err := ts.s.db.Queries().FinishRecording(ctx, store.FinishRecordingParams{
		EndMs: at(12, 9, 21).UnixMilli(), SizeBytes: 100, Status: "complete", UpdatedAt: 2, ID: cam2live,
	}); err != nil {
		t.Fatal(err)
	}
	st.ApplyRetention(ctx)
	if exists(cam2live) {
		t.Fatal("file finished after the camera was deleted kept")
	}

	// 默认保留录像；系统状态中显示已删除的摄像头留下的录像，可以删除
	if rec := ts.do(t, req{method: http.MethodDelete, header: admin, path: "/api/v1/cameras/3"}); rec.Code != http.StatusNoContent || !exists(cam3a) {
		t.Fatalf("delete camera 3: %d", rec.Code)
	}
	deletedBytes := func() int64 {
		t.Helper()
		rec := ts.do(t, req{method: http.MethodGet, header: admin, path: "/api/v1/system/status"})
		s := decode[SystemStatus](t, rec)
		if s.Storage == nil || s.Storage.DeletedCamerasBytes == nil || s.Storage.RecordingsBytes != 200 {
			t.Fatalf("storage %+v", s.Storage)
		}
		return *s.Storage.DeletedCamerasBytes
	}
	if n := deletedBytes(); n != 100 {
		t.Fatalf("deleted cameras bytes %d", n)
	}
	if code, r := clear(RecordingClearInput{DeletedCameras: ptr(true)}); code != http.StatusOK || r.Files != 1 || exists(cam3a) {
		t.Fatalf("clear deleted cameras: %d %+v", code, r)
	}
	rec := ts.do(t, req{method: http.MethodGet, header: admin, path: "/api/v1/system/status"})
	if s := decode[SystemStatus](t, rec); s.Storage == nil || *s.Storage.DeletedCamerasBytes != 0 || !strings.Contains(rec.Body.String(), `"deletedCamerasBytes":0`) {
		t.Fatalf("after clearing deleted cameras: %s", rec.Body)
	}
}

func TestTimelineAndCalendar(t *testing.T) {
	ts := newTestServer(t)
	ts.setup(t)
	admin := ts.bearer(t, "admin")
	if rec := ts.do(t, req{method: http.MethodPost, path: "/api/v1/cameras", header: admin,
		body: CameraInput{Name: ptr("门口"), MainUrl: ptr("rtsp://192.168.1.64/stream1")}}); rec.Code != http.StatusCreated {
		t.Fatalf("create camera: %d %s", rec.Code, rec.Body)
	}
	cst := time.FixedZone("CST", 8*3600)
	at := func(day, h, m, s int) time.Time { return time.Date(2026, 12, day, h, m, s, 0, cst) }
	ctx := context.Background()
	add := func(path, status string, start, end time.Time) {
		if _, err := ts.s.db.Queries().CreateRecording(ctx, store.CreateRecordingParams{
			CameraID: 1, Path: path, StartMs: start.UnixMilli(), EndMs: end.UnixMilli(), Status: status, CreatedAt: 1, UpdatedAt: 1,
		}); err != nil {
			t.Fatal(err)
		}
	}
	// 11 日 23:45 起两个相邻文件（间隔 1 秒，合并），跨到 12 日；12 日 08:00 一段；15 日一个损坏的文件
	add("a", "complete", at(11, 23, 45, 0), at(12, 0, 0, 0))
	add("b", "complete", at(12, 0, 0, 1), at(12, 0, 15, 0))
	add("c", "recording", at(12, 8, 0, 0), at(12, 8, 5, 0))
	add("d", "damaged", at(15, 8, 0, 0), at(15, 8, 5, 0))

	rec := ts.do(t, req{method: http.MethodGet, header: admin,
		path: "/api/v1/cameras/1/timeline?from=2026-12-12T00:00:00%2B08:00&to=2026-12-13T00:00:00%2B08:00"})
	if rec.Code != http.StatusOK {
		t.Fatalf("timeline: %d %s", rec.Code, rec.Body)
	}
	tl := decode[Timeline](t, rec)
	if len(tl.Recordings) != 2 || !tl.Recordings[0].Start.Equal(at(12, 0, 0, 0)) || !tl.Recordings[0].End.Equal(at(12, 0, 15, 0)) ||
		!tl.Recordings[1].Start.Equal(at(12, 8, 0, 0)) || tl.MotionEvents == nil {
		t.Fatalf("timeline %+v", tl)
	}
	if _, off := tl.Recordings[0].Start.Zone(); off != 8*3600 {
		t.Errorf("times should use the offset of from: %v", tl.Recordings[0].Start)
	}

	// 移动片段：11 日 23:59:55 起跨到 12 日（不裁剪），12 日 08:01 一段，12 日 08:03 起还在进行中；13 日的不返回
	addMotion := func(start time.Time, end *time.Time, peak float64) {
		id, err := ts.s.db.Queries().CreateMotionEvent(ctx, store.CreateMotionEventParams{CameraID: 1, StartMs: start.UnixMilli(), PeakScore: peak})
		if err != nil {
			t.Fatal(err)
		}
		if end != nil {
			_ = ts.s.db.Queries().FinishMotionEvent(ctx, store.FinishMotionEventParams{EndMs: sql.NullInt64{Int64: end.UnixMilli(), Valid: true}, PeakScore: peak, ID: id})
		}
	}
	addMotion(at(11, 23, 59, 55), ptr(at(12, 0, 0, 10)), 0.1)
	addMotion(at(12, 8, 1, 0), ptr(at(12, 8, 1, 30)), 0.4)
	addMotion(at(12, 8, 3, 0), nil, 0.2)
	addMotion(at(13, 9, 0, 0), ptr(at(13, 9, 0, 5)), 0.3)
	rec = ts.do(t, req{method: http.MethodGet, header: admin,
		path: "/api/v1/cameras/1/timeline?from=2026-12-12T00:00:00%2B08:00&to=2026-12-13T00:00:00%2B08:00"})
	tl = decode[Timeline](t, rec)
	if m := tl.MotionEvents; len(m) != 3 || !m[0].Start.Equal(at(11, 23, 59, 55)) || m[1].Peak != 0.4 || m[1].Ongoing ||
		!m[2].Ongoing || m[2].End.Before(m[2].Start) {
		t.Fatalf("motion events %+v", tl.MotionEvents)
	}

	// 上一个、下一个移动片段
	list := func(q string) []MotionEvent {
		t.Helper()
		rec := ts.do(t, req{method: http.MethodGet, header: admin, path: "/api/v1/cameras/1/motion-events?" + q})
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", q, rec.Code, rec.Body)
		}
		return decode[[]MotionEvent](t, rec)
	}
	if m := list("at=2026-12-12T08:01:00%2B08:00&direction=forward"); len(m) != 1 || !m[0].Start.Equal(at(12, 8, 3, 0)) {
		t.Fatalf("next %+v", m)
	}
	if m := list("at=2026-12-12T08:01:00%2B08:00&direction=backward&limit=5"); len(m) != 1 || !m[0].Start.Equal(at(11, 23, 59, 55)) {
		t.Fatalf("previous %+v", m)
	}
	if m := list("at=2026-12-14T00:00:00%2B08:00&direction=forward"); len(m) != 0 {
		t.Fatalf("after the last event %+v", m)
	}
	if rec := ts.do(t, req{method: http.MethodGet, header: admin, path: "/api/v1/cameras/1/motion-events?at=2026-12-14T00:00:00Z&direction=up"}); rec.Code != http.StatusBadRequest {
		t.Errorf("bad direction: %d", rec.Code)
	}
	if rec := ts.do(t, req{method: http.MethodGet, header: admin, path: "/api/v1/cameras/9/motion-events?at=2026-12-14T00:00:00Z&direction=forward"}); rec.Code != http.StatusNotFound {
		t.Errorf("unknown camera: %d", rec.Code)
	}

	for _, q := range []string{
		"from=2026-12-13T00:00:00Z&to=2026-12-12T00:00:00Z",
		"from=2026-12-10T00:00:00Z&to=2026-12-13T00:00:00Z",
		"from=yesterday&to=2026-12-12T00:00:00Z",
	} {
		if rec := ts.do(t, req{method: http.MethodGet, header: admin, path: "/api/v1/cameras/1/timeline?" + q}); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", q, rec.Code)
		}
	}

	rec = ts.do(t, req{method: http.MethodGet, header: admin, path: "/api/v1/cameras/1/calendar?month=2026-12"})
	cal := decode[Calendar](t, rec)
	if rec.Code != http.StatusOK || cal.Timezone != "Asia/Shanghai" || len(cal.Days) != 2 ||
		cal.Days[0].String() != "2026-12-11" || cal.Days[1].String() != "2026-12-12" {
		t.Fatalf("calendar: %d %+v", rec.Code, cal)
	}
	if rec := ts.do(t, req{method: http.MethodGet, header: admin, path: "/api/v1/cameras/1/calendar?month=2026-13"}); rec.Code != http.StatusBadRequest {
		t.Errorf("bad month: %d", rec.Code)
	}
	if rec := ts.do(t, req{method: http.MethodGet, header: admin, path: "/api/v1/cameras/9/calendar?month=2026-12"}); rec.Code != http.StatusNotFound {
		t.Errorf("unknown camera: %d", rec.Code)
	}
}
