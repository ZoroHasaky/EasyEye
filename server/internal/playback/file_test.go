package playback

import (
	"bytes"
	"testing"
	"time"

	"github.com/Eyevinn/mp4ff/mp4"
)

// 用真实的 fMP4（recording 包的测试文件）生成分片：只读切分点之间的片段，结果能被解析，帧数和时间连续。
func TestSegmentsFromRealFile(t *testing.T) {
	const path = "../recording/testdata/10s.mp4"
	r, err := Open(path, t0)
	if err != nil {
		t.Fatal(err)
	}
	w, err := BuildWindow([]*Recording{r}, t0)
	if err != nil {
		t.Fatal(err)
	}
	init, err := w.ReadInit()
	if err != nil || !bytes.Contains(init[:16], []byte("ftyp")) {
		t.Fatalf("init: %v", err)
	}
	var videoFrames int
	var nextDTS uint64
	for seg := range r.Cuts {
		var buf bytes.Buffer
		if err := w.WriteSegment(&buf, 0, seg); err != nil {
			t.Fatalf("segment %d: %v", seg, err)
		}
		f, err := mp4.DecodeFile(bytes.NewReader(buf.Bytes()))
		if err != nil || len(f.Segments) != 1 {
			t.Fatalf("segment %d does not decode: %v", seg, err)
		}
		for _, frag := range f.Segments[0].Fragments {
			for _, traf := range frag.Moof.Trafs {
				if traf.Tfhd.TrackID != 1 {
					continue
				}
				if got := traf.Tfdt.BaseMediaDecodeTime(); got != nextDTS {
					t.Fatalf("segment %d starts at %d, want %d", seg, got, nextDTS)
				}
				for _, trun := range traf.Truns {
					for i, s := range trun.Samples {
						if i == 0 && trun == traf.Truns[0] && s.Flags&0x00010000 != 0 {
							t.Fatalf("segment %d does not start with a keyframe", seg)
						}
						nextDTS += uint64(s.Dur)
					}
					videoFrames += len(trun.Samples)
				}
			}
		}
	}
	// 10 秒 25 fps
	if videoFrames != 250 {
		t.Fatalf("%d video frames, want 250", videoFrames)
	}
	if d := w.End().Sub(t0); d < 9*time.Second || d > 11*time.Second {
		t.Fatalf("window length %v", d)
	}
}
