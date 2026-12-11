package playback

import (
	"io"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"easyeye/internal/recording"
)

var t0 = time.Date(2026, 12, 10, 16, 0, 0, 0, time.FixedZone("CST", 8*3600))

// fakeRec 生成一段 25 fps、每 2 秒一个关键帧的视频录像的索引信息。init 不同表示编码参数不同。
func fakeRec(start time.Time, seconds int, init string) *Recording {
	const ts, frameDur = 90000, 3600
	f := &recording.File{Tracks: []recording.Track{{ID: 1, Kind: "video", Codec: "avc1", Timescale: ts}}}
	var p recording.Part
	for i := 0; i < seconds*25; i++ {
		p.Samples = append(p.Samples, recording.Sample{Track: 1, DTS: uint64(i * frameDur), Duration: frameDur, Sync: i%50 == 0})
	}
	f.Parts = []recording.Part{p}
	return &Recording{Start: start, Duration: f.Duration(), Timescale: ts, Cuts: recording.CutPoints(f, recording.MinCut), InitHash: []byte(init)}
}

func extinfSum(pl string) (sum float64, n int) {
	for _, line := range strings.Split(pl, "\n") {
		if v, ok := strings.CutPrefix(line, "#EXTINF:"); ok {
			f, _ := strconv.ParseFloat(strings.TrimSuffix(v, ","), 64)
			sum += f
			n++
		}
	}
	return
}

func uri(file, seg int) string { return "s" + strconv.Itoa(file) + "_" + strconv.Itoa(seg) }

func TestCutPoints(t *testing.T) {
	r := fakeRec(t0, 20, "a")
	// 关键帧每 2 秒一个，分片至少 4 秒：切分点在 0、4、8、12、16 秒
	if len(r.Cuts) != 5 || r.Cuts[1].DTS != 4*90000 {
		t.Fatalf("cuts %+v", r.Cuts)
	}
}

// MediaMTX 的解码时间不从 0 开始：窗口时长不能受影响
func TestWindowWithNonZeroDTS(t *testing.T) {
	r := fakeRec(t0, 60, "a")
	for i := range r.Cuts {
		r.Cuts[i].DTS += 123456789
	}
	w, err := BuildWindow([]*Recording{r}, t0)
	if err != nil || !w.End().Equal(t0.Add(60*time.Second)) {
		t.Fatalf("end %v err %v", w.End(), err)
	}
	if sum, _ := extinfSum(w.Playlist(uri)); math.Abs(sum-60) > 0.01 {
		t.Fatalf("EXTINF sum %.3f", sum)
	}
}

func TestLivePlaylist(t *testing.T) {
	a, b := fakeRec(t0, 60, "a"), fakeRec(t0.Add(60*time.Second), 30, "a")
	b.Live = true
	w, err := BuildWindow([]*Recording{a, b}, t0)
	if err != nil || len(w.Files) != 2 || !w.Live() {
		t.Fatalf("window %v %v", w, err)
	}
	pl := w.Playlist(uri)
	// 正在写入的文件：最后一个切分点（28 秒）之后还在录，不列出；列表不结束
	if strings.Contains(pl, "#EXT-X-ENDLIST") || !strings.Contains(pl, "PLAYLIST-TYPE:EVENT") || strings.Contains(pl, "s1_7\n") {
		t.Fatalf("live playlist:\n%s", pl)
	}
	if sum, n := extinfSum(pl); math.Abs(sum-88) > 0.01 || n != 15+7 {
		t.Fatalf("EXTINF sum %.3f n %d\n%s", sum, n, pl)
	}
	if err := w.WriteSegment(io.Discard, 1, 7); err == nil {
		t.Fatal("the segment being recorded must not be served")
	}
	// 正在写入的文件之后不再接别的文件
	c := fakeRec(t0.Add(90*time.Second), 30, "a")
	if w, _ := BuildWindow([]*Recording{a, b, c}, t0); len(w.Files) != 2 {
		t.Fatalf("files after live: %d", len(w.Files))
	}
}

func TestWindowContiguousFiles(t *testing.T) {
	a, b := fakeRec(t0, 120, "a"), fakeRec(t0.Add(120*time.Second), 120, "a")
	w, err := BuildWindow([]*Recording{b, a}, t0.Add(30*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Files) != 2 || !w.Start.Equal(t0) || !w.End().Equal(t0.Add(240*time.Second)) {
		t.Fatalf("window %v..%v files %d", w.Start, w.End(), len(w.Files))
	}
	pl := w.Playlist(uri)
	if sum, _ := extinfSum(pl); math.Abs(sum-240) > 0.01 {
		t.Fatalf("EXTINF sum %.3f, want 240\n%s", sum, pl)
	}
	if strings.Count(pl, "#EXT-X-PROGRAM-DATE-TIME") != 2 || !strings.Contains(pl, "#EXT-X-PROGRAM-DATE-TIME:2026-12-10T16:02:00.000+08:00") {
		t.Fatalf("each file needs its own PDT:\n%s", pl)
	}
}

func TestWindowFillsSmallGapSoTimeStaysAligned(t *testing.T) {
	a, b := fakeRec(t0, 60, "a"), fakeRec(t0.Add(61500*time.Millisecond), 60, "a")
	w, err := BuildWindow([]*Recording{a, b}, t0)
	if err != nil || len(w.Files) != 2 {
		t.Fatalf("files %v err %v", w, err)
	}
	// 1.5 秒空隙并入第一个文件的最后一个分片，窗口总时长等于实际经过的时间
	if !w.End().Equal(t0.Add(121500 * time.Millisecond)) {
		t.Fatalf("end %v", w.End())
	}
	if sum, _ := extinfSum(w.Playlist(uri)); math.Abs(sum-121.5) > 0.01 {
		t.Fatalf("EXTINF sum %.3f", sum)
	}
}

func TestWindowBreaksOnLargeGapOrCodecChange(t *testing.T) {
	a := fakeRec(t0, 60, "a")
	gap := fakeRec(t0.Add(63*time.Second), 60, "a")
	codec := fakeRec(t0.Add(60*time.Second), 60, "b")
	for name, next := range map[string]*Recording{"gap": gap, "codec": codec} {
		w, err := BuildWindow([]*Recording{a, next}, t0)
		if err != nil || len(w.Files) != 1 {
			t.Errorf("%s: want 1 file, got %v err %v", name, len(w.Files), err)
		}
	}
	// 请求的时刻落在空隙里：从下一段录像开始
	w, err := BuildWindow([]*Recording{a, gap}, t0.Add(61*time.Second))
	if err != nil || !w.Start.Equal(gap.Start) {
		t.Fatalf("start %v err %v", w.Start, err)
	}
	if _, err := BuildWindow([]*Recording{a}, t0.Add(time.Hour)); err == nil {
		t.Fatal("want error after last recording")
	}
}

func TestWindowOverlappingFileNamesDoNotGoBackwards(t *testing.T) {
	// 文件名时间比上一个文件的实际结束早 1.9 秒（M0-2 实测的接收延迟）
	a, b := fakeRec(t0, 60, "a"), fakeRec(t0.Add(58100*time.Millisecond), 60, "a")
	w, err := BuildWindow([]*Recording{a, b}, t0)
	if err != nil || len(w.Files) != 2 {
		t.Fatal(err)
	}
	if w.offset[1] != 60*time.Second || !w.End().Equal(t0.Add(120*time.Second)) {
		t.Fatalf("offset %v end %v", w.offset[1], w.End())
	}
}
