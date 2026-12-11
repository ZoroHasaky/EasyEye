package httpapi

import (
	"context"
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
