package recording

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"easyeye/internal/db"
	"easyeye/internal/db/store"
)

// testdata/10s.mp4：ffmpeg 生成的 10 秒 fMP4（160x90 H.264，每秒一个关键帧，AAC），片段约 0.7 秒，
// 与 MediaMTX 一样片段不一定从关键帧开始：
//
//	ffmpeg -f lavfi -i testsrc2=size=160x90:rate=25 -f lavfi -i sine=frequency=440:sample_rate=48000 -t 10 \
//	  -c:v libx264 -preset ultrafast -profile:v baseline -crf 35 -g 25 -keyint_min 25 -sc_threshold 0 -pix_fmt yuv420p \
//	  -c:a aac -b:a 24k -movflags empty_moov+default_base_moof -frag_duration 700000 10s.mp4
const fixture = "testdata/10s.mp4"

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestScannerIncremental(t *testing.T) {
	data, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	whole, err := ParseFile(fixture)
	if err != nil || whole.Truncated || whole.Duration() < 9*time.Second {
		t.Fatalf("parse: %v truncated=%v duration=%v", err, whole.Truncated, whole.Duration())
	}
	// 每次多给 7 KB，模拟文件正在写入
	var sc Scanner
	var parts []Part
	for n := 0; n < len(data); n += 7000 {
		end := min(n+7000, len(data))
		if err := sc.Scan(bytes.NewReader(data[:end]), int64(end)); err != nil {
			t.Fatal(err)
		}
		if end < len(data) && sc.Pos() > int64(end) {
			t.Fatalf("pos %d beyond data %d", sc.Pos(), end)
		}
		parts = append(parts, sc.Drain()...)
	}
	if sc.File().Truncated || len(parts) != len(whole.Parts) || sc.Pos() != int64(len(data)) {
		t.Fatalf("incremental %d parts (truncated %v), whole %d", len(parts), sc.File().Truncated, len(whole.Parts))
	}
}

func TestCutsRoundTrip(t *testing.T) {
	f, err := ParseFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	v, _ := f.Video()
	cuts := CutPoints(f, MinCut)
	// 关键帧每秒一个，分片至少 4 秒：约 0、4、8 秒
	ts := uint64(v.Timescale)
	if len(cuts) != 3 || cuts[1].DTS-cuts[0].DTS < 4*ts || cuts[1].DTS-cuts[0].DTS >= 5*ts {
		t.Fatalf("cuts %+v (timescale %d)", cuts, v.Timescale)
	}
	for _, c := range cuts {
		if c.Offset < f.InitEnd {
			t.Fatalf("cut offset %d before init end %d", c.Offset, f.InitEnd)
		}
	}
	b := EncodeCuts(v.Timescale, cuts)
	gotTS, got, err := DecodeCuts(b)
	if err != nil || gotTS != v.Timescale || len(got) != len(cuts) {
		t.Fatalf("decode: %v %d %v", err, gotTS, got)
	}
	for i := range got {
		if got[i] != cuts[i] {
			t.Fatalf("cut %d: %+v != %+v", i, got[i], cuts[i])
		}
	}
	for _, bad := range [][]byte{nil, {2}, b[:len(b)-1], {1, 0, 0}} {
		if _, _, err := DecodeCuts(bad); err == nil {
			t.Errorf("DecodeCuts(%v) should fail", bad)
		}
	}
}

func TestParseName(t *testing.T) {
	id, start, err := ParseName("cam_12_main/2026-12-11/10-05-03-123456_+0800.mp4")
	want := time.Date(2026, 12, 11, 2, 5, 3, 123456000, time.UTC)
	if err != nil || id != 12 || !start.Equal(want) {
		t.Fatalf("got %d %v %v", id, start, err)
	}
	// 系统时区为 UTC 时（例如 CI）MediaMTX 写 Z
	if _, start, err := ParseName("cam_1_main/2026-12-11/02-38-07-582522_Z.mp4"); err != nil ||
		!start.Equal(time.Date(2026, 12, 11, 2, 38, 7, 582522000, time.UTC)) {
		t.Fatalf("UTC name: %v %v", start, err)
	}
	for _, bad := range []string{
		"cam_12_sub/2026-12-11/10-05-03-123456_+0800.mp4",      // 子码流不录像
		"cam_12_main_src/2026-12-11/10-05-03-123456_+0800.mp4", // 中继的输入
		"cam_x_main/2026-12-11/10-05-03-123456_+0800.mp4",
		"cam_1_main/2026-12-11/10-05-03_+0800.mp4",
		"../cam_1_main/2026-12-11/10-05-03-123456_+0800.mp4",
	} {
		if _, _, err := ParseName(bad); err == nil {
			t.Errorf("%q should not parse", bad)
		}
	}
}

type env struct {
	x    *Indexer
	db   *db.DB
	root string
	now  time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	d, err := db.Open(ctx, filepath.Join(dir, "easyeye.db"), quiet)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	if _, err := d.Queries().CreateCamera(ctx, store.CreateCameraParams{
		Name: "门口", MainUrl: "rtsp://192.168.1.64/1", Enabled: 1, RecordEnabled: 1, RecordAudio: 1,
		RetentionDays: 7, MotionSensitivity: 5, StreamInfo: "{}", CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	e := &env{db: d, root: filepath.Join(dir, "rec"), now: time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)}
	e.x = NewIndexer(d, e.root, quiet)
	e.x.now = func() time.Time { return e.now }
	return e
}

// write 把 fixture 的前 n 字节写到录像目录下的 rel，返回绝对路径。
func (e *env) write(t *testing.T, rel string, n int) string {
	t.Helper()
	data, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(e.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, data[:min(n, len(data))], 0o644); err != nil {
		t.Fatal(err)
	}
	old := e.now.Add(-time.Hour)
	_ = os.Chtimes(p, old, old)
	return p
}

func (e *env) row(t *testing.T, rel string) store.RecordingSegment {
	t.Helper()
	r, err := e.db.Queries().GetRecordingByPath(context.Background(), rel)
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	return r
}

const rel1 = "cam_1_main/2026-12-11/10-00-00-000000_+0800.mp4"

func TestIndexerHooks(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	p := e.write(t, rel1, 60000) // 写了一部分
	e.x.SegmentCreated(ctx, p)
	if r := e.row(t, rel1); r.Status != StatusRecording || r.StartMs != time.Date(2026, 12, 11, 2, 0, 0, 0, time.UTC).UnixMilli() {
		t.Fatalf("created: %+v", r)
	}
	e.x.scanTracked(ctx)
	if r := e.row(t, rel1); r.EndMs <= r.StartMs || r.SizeBytes == 0 || len(r.InitHash) != 32 {
		t.Fatalf("progress not saved: %+v", r)
	}

	e.write(t, rel1, 1<<30) // 写完
	e.x.SegmentCompleted(ctx, p)
	r := e.row(t, rel1)
	ts, cuts, err := DecodeCuts(r.CutIndex)
	if r.Status != StatusComplete || err != nil || ts == 0 || len(cuts) != 3 {
		t.Fatalf("completed: status %s, cuts %v %v", r.Status, cuts, err)
	}
	if d := time.Duration(r.EndMs-r.StartMs) * time.Millisecond; d < 9*time.Second || d > 11*time.Second {
		t.Fatalf("duration %v", d)
	}
	if len(e.x.tracked) != 0 {
		t.Fatal("still tracked after completion")
	}

	// 同名文件被重新创建（MediaMTX 写入出错后重来）：重新跟踪
	e.x.SegmentCreated(ctx, p)
	if r := e.row(t, rel1); r.Status != StatusRecording || len(r.CutIndex) != 0 || len(e.x.tracked) != 1 {
		t.Fatalf("reopened: %+v tracked %d", r.Status, len(e.x.tracked))
	}
	e.x.SegmentCompleted(ctx, p)
	if r := e.row(t, rel1); r.Status != StatusComplete {
		t.Fatalf("after reopen: %s", r.Status)
	}

	// 录像目录之外的路径被忽略
	e.x.SegmentCreated(ctx, filepath.Join(filepath.Dir(e.root), "cam_1_main", "2026-12-11", "10-00-00-000000_+0800.mp4"))
	if len(e.x.tracked) != 0 {
		t.Fatal("path outside recordings dir tracked")
	}
}

func TestReconcile(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	// 1：有文件没有索引；2：状态为 recording，但没有在跟踪（异常退出后），文件末尾不完整；
	// 3：有索引没有文件；4：无法解析；5：刚修改过，可能还在写入
	r2 := "cam_1_main/2026-12-11/10-15-00-000000_+0800.mp4"
	r3 := "cam_1_main/2026-12-11/09-00-00-000000_+0800.mp4"
	r4 := "cam_1_main/2026-12-11/10-30-00-000000_+0800.mp4"
	r5 := "cam_1_main/2026-12-11/10-45-00-000000_+0800.mp4"
	e.write(t, rel1, 1<<30)
	e.write(t, r2, 150000)
	for _, rel := range []string{r2, r3} {
		_, start, _ := ParseName(rel)
		if _, err := e.db.Queries().CreateRecording(ctx, store.CreateRecordingParams{
			CameraID: 1, Path: rel, StartMs: start.UnixMilli(), EndMs: start.UnixMilli(), Status: StatusRecording, CreatedAt: 1, UpdatedAt: 1,
		}); err != nil {
			t.Fatal(err)
		}
	}
	e.write(t, r4, 100)
	p5 := e.write(t, r5, 1<<30)
	_ = os.Chtimes(p5, e.now, e.now)
	e.write(t, "cam_1_sub/2026-12-11/10-00-00-000000_+0800.mp4", 1<<30) // 不是主码流

	e.x.started = true // 模拟运行中的定时对账
	if err := e.x.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if r := e.row(t, rel1); r.Status != StatusComplete || len(r.CutIndex) == 0 {
		t.Errorf("file without index: %+v", r.Status)
	}
	if r := e.row(t, r2); r.Status != StatusComplete || r.EndMs <= r.StartMs || r.SizeBytes >= 150000 {
		t.Errorf("stale recording: status %s size %d", r.Status, r.SizeBytes)
	}
	if _, err := e.db.Queries().GetRecordingByPath(ctx, r3); err == nil {
		t.Error("index entry of a missing file was kept")
	}
	if r := e.row(t, r4); r.Status != StatusDamaged {
		t.Errorf("unparsable file: %s", r.Status)
	}
	if _, err := e.db.Queries().GetRecordingByPath(ctx, r5); err == nil {
		t.Error("file still being written was indexed")
	}
	rows, _ := e.db.Queries().ListRecordingFiles(ctx)
	if len(rows) != 3 {
		t.Errorf("%d rows, want 3", len(rows))
	}

	// 启动时的第一次对账：MediaMTX 还没启动，刚修改过的文件也一并处理
	x := NewIndexer(e.db, e.root, quiet)
	x.now = e.x.now
	if err := x.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if r := e.row(t, r5); r.Status != StatusComplete {
		t.Errorf("startup reconcile skipped a recently modified file: %s", r.Status)
	}
}

func TestLive(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	p := e.write(t, rel1, 150000)
	e.x.SegmentCreated(ctx, p)
	if _, ok := e.x.Live(rel1); ok {
		t.Fatal("live info before the first scan")
	}
	e.x.scanTracked(ctx)
	l, ok := e.x.Live(rel1)
	if !ok || l.Timescale == 0 || len(l.Cuts) == 0 || len(l.InitHash) != 32 {
		t.Fatalf("live %+v %v", l, ok)
	}
	e.x.SegmentCompleted(ctx, p)
	if _, ok := e.x.Live(rel1); ok {
		t.Fatal("still live after completion")
	}
}

// 不到 1 秒的文件：两个钩子几乎同时启动，segment-complete 先到。之后到达的 segment-create 不能把它重新当作正在写入，
// 否则它一直停在 recording，回放到它就以为后面没有录像了（2026-12-15 本地测试时遇到）
func TestSegmentCompletedBeforeCreated(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	p := e.write(t, rel1, 1<<30)
	e.x.SegmentCompleted(ctx, p)
	e.x.SegmentCreated(ctx, p)
	if r := e.row(t, rel1); r.Status != StatusComplete || len(e.x.tracked) != 0 {
		t.Fatalf("status %s, tracked %d", r.Status, len(e.x.tracked))
	}
	// 过了一段时间再收到 segment-create：是 MediaMTX 重新创建了同名文件，照常跟踪
	e.x.SegmentCompleted(ctx, p)
	e.now = e.now.Add(2 * staleAfter)
	e.x.SegmentCreated(ctx, p)
	if r := e.row(t, rel1); r.Status != StatusRecording || len(e.x.tracked) != 1 {
		t.Fatalf("re-created file: status %s, tracked %d", r.Status, len(e.x.tracked))
	}
}

// 跟踪中的文件不再变长（segment-complete 丢了）：对账时收尾，不再一直是 recording
func TestReconcileFinishesFileThatStoppedGrowing(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	p := e.write(t, rel1, 150000)
	e.x.SegmentCreated(ctx, p)
	e.x.scanTracked(ctx)
	e.x.started = true
	e.now = e.now.Add(time.Minute)
	if err := e.x.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if len(e.x.tracked) != 1 {
		t.Fatal("file finished while it may still be written")
	}
	e.now = e.now.Add(trackedStaleAfter)
	if err := e.x.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if r := e.row(t, rel1); r.Status != StatusComplete || len(e.x.tracked) != 0 {
		t.Fatalf("status %s, tracked %d", r.Status, len(e.x.tracked))
	}
}
