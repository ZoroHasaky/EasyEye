package httpapi

import (
	"context"
	"database/sql"
	"net/http"
	"testing"
	"time"

	"easyeye/internal/db/store"
)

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
