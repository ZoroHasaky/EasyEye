// Package playback 把 MediaMTX 的 fMP4 录像重新封装为 HLS 点播（docs/03 §5）。
// 只复制帧数据，不解码。
package playback

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/Eyevinn/mp4ff/mp4"

	"easyeye/internal/recording"
)

var (
	ErrNoSegment = errors.New("segment out of range")
	ErrRecording = errors.New("segment is still being recorded")
)

// MaxGap 是同一个回放窗口内允许的文件间空隙，更大的空隙视为没有录像。
const MaxGap = recording.MergeGap

// MaxWindow 是一个回放窗口的最长时长。
const MaxWindow = time.Hour

// Recording 是一个录像文件的回放信息，来自录像索引。
type Recording struct {
	ID        int64
	Path      string    // 绝对路径
	Start     time.Time // 来自文件名，即第一帧的接收时间
	Duration  time.Duration
	Timescale uint32 // 视频 timescale
	Cuts      []recording.Cut
	InitHash  []byte
	Live      bool // 正在写入
}

// Open 完整解析录像文件，计算切分点。用于没有索引的场合（M0 实验台、测试）。
func Open(path string, start time.Time) (*Recording, error) {
	f, err := recording.ParseFile(path)
	if err != nil {
		return nil, err
	}
	v, ok := f.Video()
	if !ok {
		return nil, errors.New("recording has no video track")
	}
	init, err := readInit(path, f.InitEnd)
	if err != nil {
		return nil, err
	}
	r := &Recording{
		Path: path, Start: start, Duration: f.Duration(), Timescale: v.Timescale,
		Cuts: recording.CutPoints(f, recording.MinCut), InitHash: recording.InitHash(init),
	}
	if len(r.Cuts) == 0 {
		return nil, errors.New("recording has no video keyframe")
	}
	return r, nil
}

func (r *Recording) cutTime(i int) time.Duration {
	return ticks(r.Cuts[i].DTS-r.Cuts[0].DTS, r.Timescale)
}

// playable 返回可以播放的时长。MediaMTX 的每个录像文件都从关键帧开始，所以第一个切分点就是第一帧，
// Duration（从第一帧算起）就是从第一个切分点起的时长。解码时间不一定从 0 开始，不能用 Cuts[0].DTS 换算。
func (r *Recording) playable() time.Duration { return r.Duration }

// Window 是一段连续的录像，播放器把它当作一个点播列表（docs/03 §5.1）。
// 窗口内的媒体时间与实际时间一一对应：实际时刻 = Start + 播放位置。
type Window struct {
	Start  time.Time
	Files  []*Recording
	offset []time.Duration // 每个文件第一个切分点在窗口内的位置
	end    []time.Duration // 每个文件在窗口内的结束位置（含填补的空隙）
}

// End 返回窗口结束的实际时间。
func (w *Window) End() time.Time { return w.Start.Add(w.end[len(w.end)-1]) }

// Live 表示窗口中包含正在写入的文件，列表需要定期刷新。
func (w *Window) Live() bool { return w.Files[len(w.Files)-1].Live }

// BuildWindow 从按开始时间排序的录像中，找出包含 at 的连续录像段（at 落在空隙里时取之后的第一段）。
// 窗口不超过 MaxWindow，并在编码参数（InitHash）变化处断开。
func BuildWindow(recs []*Recording, at time.Time) (*Window, error) {
	sort.Slice(recs, func(i, j int) bool { return recs[i].Start.Before(recs[j].Start) })
	first := -1
	for i, r := range recs {
		if len(r.Cuts) > 0 && at.Before(r.Start.Add(r.playable())) {
			first = i
			break
		}
	}
	if first < 0 {
		return nil, errors.New("no recording at or after the requested time")
	}
	w := &Window{Start: recs[first].Start}
	for i := first; i < len(recs); i++ {
		r := recs[i]
		if len(r.Cuts) == 0 {
			break
		}
		off := r.Start.Sub(w.Start)
		if n := len(w.Files); n > 0 {
			prev := w.Files[n-1]
			gap := off - w.end[n-1]
			if prev.Live || gap > MaxGap || !bytes.Equal(prev.InitHash, r.InitHash) || off > MaxWindow {
				break
			}
			if gap > 0 {
				w.end[n-1] = off // 用上一个文件最后一帧的时长填补空隙
			} else {
				off = w.end[n-1] // 文件名时间比上一个文件结束早（接收延迟），接在后面
			}
		}
		w.Files = append(w.Files, r)
		w.offset = append(w.offset, off)
		w.end = append(w.end, off+r.playable())
	}
	return w, nil
}

// segDuration 返回文件 i 第 n 个分片的时长。
func (w *Window) segDuration(i, n int) time.Duration {
	r := w.Files[i]
	if n+1 < len(r.Cuts) {
		return r.cutTime(n+1) - r.cutTime(n)
	}
	return w.end[i] - (w.offset[i] + r.cutTime(n))
}

// Playlist 生成 HLS 点播列表。uri 生成初始化段（seg < 0）和分片的地址。
// 正在写入的文件只列出已经完整的分片（最后一个切分点之后的部分还在录），列表类型为 EVENT。
func (w *Window) Playlist(uri func(file, seg int) string) string {
	type item struct {
		file, seg int
		dur       time.Duration
	}
	var items []item
	var maxDur time.Duration
	for i, r := range w.Files {
		n := len(r.Cuts)
		if r.Live {
			n--
		}
		for s := range n {
			d := w.segDuration(i, s)
			items = append(items, item{i, s, d})
			maxDur = max(maxDur, d)
		}
	}
	var b strings.Builder
	typ := "VOD"
	if w.Live() {
		typ = "EVENT"
	}
	fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-TARGETDURATION:%d\n#EXT-X-PLAYLIST-TYPE:%s\n#EXT-X-INDEPENDENT-SEGMENTS\n",
		max(1, int(maxDur.Seconds()+0.999)), typ)
	fmt.Fprintf(&b, "#EXT-X-MAP:URI=%q\n", uri(0, -1))
	last := -1
	for _, it := range items {
		if it.file != last {
			start := w.Start.Add(w.offset[it.file] + w.Files[it.file].cutTime(it.seg))
			fmt.Fprintf(&b, "#EXT-X-PROGRAM-DATE-TIME:%s\n", start.Format("2006-01-02T15:04:05.000Z07:00"))
			last = it.file
		}
		fmt.Fprintf(&b, "#EXTINF:%.3f,\n%s\n", it.dur.Seconds(), uri(it.file, it.seg))
	}
	if !w.Live() {
		b.WriteString("#EXT-X-ENDLIST\n")
	}
	return b.String()
}

// ReadInit 返回窗口的初始化段（第一个文件的 ftyp + moov；窗口内编码参数相同）。
func (w *Window) ReadInit() ([]byte, error) {
	_, init, err := recording.ReadRange(w.Files[0].Path, 0, 0)
	return init, err
}

// WriteSegment 生成一个分片（moof + mdat）：文件 file 的第 seg 个切分点到下一个切分点之间的所有帧。
// 只解析这一段的片段。解码时间改写为窗口内的连续时间；文件最后一个分片的最后一帧延长到下一个文件开始。
func (w *Window) WriteSegment(out io.Writer, file, seg int) error {
	if file < 0 || file >= len(w.Files) || seg < 0 || seg >= len(w.Files[file].Cuts) {
		return ErrNoSegment
	}
	r := w.Files[file]
	lastSeg := seg+1 == len(r.Cuts)
	if lastSeg && r.Live {
		return ErrRecording
	}
	// 关键帧所在的片段可能还带着上一段的帧，从它开始读；到下一个切分点所在的片段为止
	toOff := int64(-1)
	if !lastSeg {
		toOff = r.Cuts[seg+1].Offset
	}
	f, _, err := recording.ReadRange(r.Path, r.Cuts[seg].Offset, toOff)
	if err != nil {
		return err
	}
	v, ok := f.Video()
	if !ok {
		return errors.New("recording has no video track")
	}
	vts := float64(v.Timescale)
	from := r.Cuts[seg].DTS
	to := ^uint64(0)
	if !lastSeg {
		to = r.Cuts[seg+1].DTS
	}
	base := w.offset[file] // 文件第一个切分点在窗口内的位置
	first := r.Cuts[0].DTS

	// 每条轨道的帧，按时间范围选取（音频按秒换算到视频的时间范围）
	trackIDs := make([]uint32, 0, len(f.Tracks))
	byTrack := map[uint32][]recording.Sample{}
	scale := map[uint32]uint32{}
	for _, t := range f.Tracks {
		trackIDs = append(trackIDs, t.ID)
		scale[t.ID] = t.Timescale
	}
	fromSec, toSec := float64(from)/vts, float64(to)/vts
	for _, p := range f.Parts {
		for _, s := range p.Samples {
			sec := float64(s.DTS) / float64(scale[s.Track])
			if s.Track == v.ID {
				if s.DTS >= from && s.DTS < to {
					byTrack[s.Track] = append(byTrack[s.Track], s)
				}
			} else if sec >= fromSec && (sec < toSec || lastSeg) {
				byTrack[s.Track] = append(byTrack[s.Track], s)
			}
		}
	}
	frag, err := mp4.CreateMultiTrackFragment(uint32(seg+1+file*100000), trackIDs)
	if err != nil {
		return err
	}
	fh, err := os.Open(r.Path)
	if err != nil {
		return err
	}
	defer fh.Close()
	for _, id := range trackIDs {
		ss := byTrack[id]
		ts := scale[id]
		firstInTrack := uint64(float64(first) / vts * float64(ts))
		offTicks := uint64(base.Seconds() * float64(ts))
		for i, s := range ss {
			data := make([]byte, s.Size)
			if _, err := fh.ReadAt(data, s.Offset); err != nil {
				return fmt.Errorf("read sample: %w", err)
			}
			dur := s.Duration
			if lastSeg && i == len(ss)-1 && id == v.ID {
				// 延长最后一帧，填补到下一个文件开始（或窗口结束）的空隙
				endTicks := uint64(w.end[file].Seconds() * float64(ts))
				cur := offTicks + (s.DTS - min(s.DTS, firstInTrack))
				if endTicks > cur {
					dur = uint32(endTicks - cur)
				}
			}
			flags := uint32(0x01010000) // 非关键帧
			if s.Sync || id != v.ID {
				flags = 0x02000000
			}
			fs := mp4.FullSample{
				Sample:     mp4.Sample{Flags: flags, Dur: dur, Size: s.Size, CompositionTimeOffset: s.CTSOffset},
				DecodeTime: offTicks + (s.DTS - min(s.DTS, firstInTrack)),
				Data:       data,
			}
			if err := frag.AddFullSampleToTrack(fs, id); err != nil {
				return err
			}
		}
	}
	return frag.Encode(out)
}

func ticks(n uint64, timescale uint32) time.Duration {
	if timescale == 0 {
		return 0
	}
	return time.Duration(float64(n) / float64(timescale) * float64(time.Second))
}

func readInit(path string, n int64) ([]byte, error) {
	fh, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	b := make([]byte, n)
	_, err = io.ReadFull(fh, b)
	return b, err
}
