// Package playback 把 MediaMTX 的 fMP4 录像重新封装为 HLS 点播（docs/03 §5）。
// 只复制帧数据，不解码。
package playback

import (
	"bytes"
	"crypto/sha256"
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

// MinSegment 是 HLS 分片的最短时长：从上一个切分点起，至少隔这么久才在下一个关键帧处切分。
const MinSegment = 4 * time.Second

// MaxGap 是同一个回放窗口内允许的文件间空隙，更大的空隙视为没有录像。
const MaxGap = 2 * time.Second

// MaxWindow 是一个回放窗口的最长时长。
const MaxWindow = time.Hour

// Recording 是一个录像文件。
type Recording struct {
	Path  string
	Start time.Time // 来自文件名，即第一帧的接收时间
	File  *recording.File
	Init  []byte // ftyp + moov
	Cuts  []Cut
}

// Cut 是一个切分点：视频关键帧在文件内的解码时间。
type Cut struct {
	DTS uint64 // 视频 timescale
}

// Open 读取录像文件的初始化段并计算切分点。
func Open(path string, start time.Time) (*Recording, error) {
	f, err := recording.ParseFile(path)
	if err != nil {
		return nil, err
	}
	fh, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	init := make([]byte, f.InitEnd)
	if _, err := io.ReadFull(fh, init); err != nil {
		return nil, err
	}
	r := &Recording{Path: path, Start: start, File: f, Init: init}
	r.Cuts = cutPoints(f, MinSegment)
	if len(r.Cuts) == 0 {
		return nil, errors.New("recording has no video keyframe")
	}
	return r, nil
}

func cutPoints(f *recording.File, min time.Duration) []Cut {
	v, ok := f.Video()
	if !ok {
		return nil
	}
	minTicks := uint64(min.Seconds() * float64(v.Timescale))
	var cuts []Cut
	for _, p := range f.Parts {
		for _, s := range p.Samples {
			if s.Track != v.ID || !s.Sync {
				continue
			}
			if len(cuts) == 0 || s.DTS-cuts[len(cuts)-1].DTS >= minTicks {
				cuts = append(cuts, Cut{DTS: s.DTS})
			}
		}
	}
	return cuts
}

// videoEnd 返回视频最后一帧结束的解码时间。
func (r *Recording) videoEnd() uint64 {
	v, _ := r.File.Video()
	var end uint64
	for _, p := range r.File.Parts {
		for _, s := range p.Samples {
			if s.Track == v.ID {
				end = s.DTS + uint64(s.Duration)
			}
		}
	}
	return end
}

func (r *Recording) timescale() uint32 {
	v, _ := r.File.Video()
	return v.Timescale
}

func (r *Recording) firstCutTime() time.Time { return r.Start }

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

// BuildWindow 从按开始时间排序的录像中，找出包含 at 的连续录像段（at 落在空隙里时取之后的第一段）。
func BuildWindow(recs []*Recording, at time.Time) (*Window, error) {
	sort.Slice(recs, func(i, j int) bool { return recs[i].Start.Before(recs[j].Start) })
	first := -1
	for i, r := range recs {
		end := r.Start.Add(ticks(r.videoEnd()-r.Cuts[0].DTS, r.timescale()))
		if at.Before(end) {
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
		off := r.Start.Sub(w.Start)
		if n := len(w.Files); n > 0 {
			prev := w.Files[n-1]
			gap := off - w.end[n-1]
			if gap > MaxGap || !bytes.Equal(hash(prev.Init), hash(r.Init)) || off > MaxWindow {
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
		w.end = append(w.end, off+ticks(r.videoEnd()-r.Cuts[0].DTS, r.timescale()))
	}
	return w, nil
}

// Playlist 生成 HLS 点播列表。uri 生成初始化段和分片的地址。
func (w *Window) Playlist(uri func(file, seg int) string) string {
	var b strings.Builder
	type item struct {
		file, seg int
		dur       time.Duration
	}
	var items []item
	var maxDur time.Duration
	for i, r := range w.Files {
		ts := r.timescale()
		for n, c := range r.Cuts {
			var d time.Duration
			if n+1 < len(r.Cuts) {
				d = ticks(r.Cuts[n+1].DTS-c.DTS, ts)
			} else {
				d = w.end[i] - (w.offset[i] + ticks(c.DTS-r.Cuts[0].DTS, ts))
			}
			items = append(items, item{i, n, d})
			maxDur = max(maxDur, d)
		}
	}
	fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-TARGETDURATION:%d\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-INDEPENDENT-SEGMENTS\n",
		int(maxDur.Seconds()+0.999))
	fmt.Fprintf(&b, "#EXT-X-MAP:URI=%q\n", uri(0, -1))
	last := -1
	for _, it := range items {
		if it.file != last {
			start := w.Start.Add(w.offset[it.file])
			fmt.Fprintf(&b, "#EXT-X-PROGRAM-DATE-TIME:%s\n", start.Format("2006-01-02T15:04:05.000Z07:00"))
			last = it.file
		}
		fmt.Fprintf(&b, "#EXTINF:%.3f,\n%s\n", it.dur.Seconds(), uri(it.file, it.seg))
	}
	b.WriteString("#EXT-X-ENDLIST\n")
	return b.String()
}

// WriteSegment 生成一个分片（moof + mdat）：文件 file 的第 seg 个切分点到下一个切分点之间的所有帧。
// 解码时间改写为窗口内的连续时间；文件最后一个分片的最后一帧延长到下一个文件开始。
func (w *Window) WriteSegment(out io.Writer, file, seg int) error {
	if file < 0 || file >= len(w.Files) || seg < 0 || seg >= len(w.Files[file].Cuts) {
		return errors.New("segment out of range")
	}
	r := w.Files[file]
	v, _ := r.File.Video()
	vts := float64(v.Timescale)
	from := r.Cuts[seg].DTS
	to := ^uint64(0)
	if seg+1 < len(r.Cuts) {
		to = r.Cuts[seg+1].DTS
	}
	lastSeg := seg+1 == len(r.Cuts)
	base := w.offset[file] // 文件第一个切分点在窗口内的位置
	first := r.Cuts[0].DTS

	// 每条轨道的帧，按时间范围选取（音频按秒换算到视频的时间范围）
	trackIDs := make([]uint32, 0, len(r.File.Tracks))
	byTrack := map[uint32][]recording.Sample{}
	scale := map[uint32]uint32{}
	for _, t := range r.File.Tracks {
		trackIDs = append(trackIDs, t.ID)
		scale[t.ID] = t.Timescale
	}
	fromSec, toSec := float64(from)/vts, float64(to)/vts
	for _, p := range r.File.Parts {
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

func hash(b []byte) []byte {
	// moov 里的 mvhd/tkhd 含创建时间和时长，比较时只看轨道描述（stsd），见 initKey
	s := sha256.Sum256(initKey(b))
	return s[:]
}

// initKey 提取初始化段中的所有 stsd box，编码参数相同的文件视为可以共用同一个初始化段。
func initKey(init []byte) []byte {
	var out []byte
	for i := 0; i+8 <= len(init); i++ {
		if string(init[i+4:i+8]) == "stsd" && i >= 0 {
			size := int(init[i])<<24 | int(init[i+1])<<16 | int(init[i+2])<<8 | int(init[i+3])
			if size >= 8 && i+size <= len(init) {
				out = append(out, init[i:i+size]...)
				i += size - 1
			}
		}
	}
	if out == nil {
		return init
	}
	return out
}
