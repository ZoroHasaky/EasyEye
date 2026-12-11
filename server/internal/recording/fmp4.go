// Package recording 解析和索引 MediaMTX 写出的 fMP4 录像文件（docs/03 §4）。
package recording

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/Eyevinn/mp4ff/mp4"
)

// Track 是录像文件中的一条轨道。
type Track struct {
	ID        uint32
	Kind      string // video 或 audio
	Codec     string // 例如 avc1、hvc1、Opus
	Timescale uint32
}

// Sample 是一帧（视频）或一个音频包。
type Sample struct {
	Track     uint32
	DTS       uint64 // 解码时间，单位为轨道 timescale
	Duration  uint32
	CTSOffset int32
	Size      uint32
	Offset    int64 // 数据在文件中的位置
	Sync      bool  // 视频关键帧
}

// Part 是一个 moof + mdat。MediaMTX 每隔 recordPartDuration 写一个。
type Part struct {
	Offset, End int64
	Samples     []Sample
}

// File 是一个录像文件的解析结果。
type File struct {
	InitEnd   int64 // ftyp + moov 结束的位置，即初始化段的长度
	Tracks    []Track
	Parts     []Part
	Truncated bool // 文件末尾有不完整的 box（正在写入，或异常退出）
}

// Video 返回视频轨道。
func (f *File) Video() (Track, bool) {
	for _, t := range f.Tracks {
		if t.Kind == "video" {
			return t, true
		}
	}
	return Track{}, false
}

// Duration 返回视频轨道从第一帧到最后一帧结束的时长。
func (f *File) Duration() time.Duration {
	v, ok := f.Video()
	if !ok || v.Timescale == 0 {
		return 0
	}
	var first, end uint64
	found := false
	for _, p := range f.Parts {
		for _, s := range p.Samples {
			if s.Track != v.ID {
				continue
			}
			if !found {
				first, found = s.DTS, true
			}
			end = s.DTS + uint64(s.Duration)
		}
	}
	if !found {
		return 0
	}
	return time.Duration((end - first) * uint64(time.Second) / uint64(v.Timescale))
}

// ParseFile 解析录像文件。只读取 box 头部和 moof，不读取帧数据；
// 遇到不完整的 box 时停止，并把 Truncated 置为 true。
func ParseFile(path string) (*File, error) {
	var sc Scanner
	if err := sc.ScanFile(path); err != nil {
		return nil, err
	}
	if sc.f.InitEnd == 0 {
		return nil, errNoMoov
	}
	return sc.File(), nil
}

var errNoMoov = errors.New("no moov box: not a complete recording")

// Scanner 增量解析正在写入的录像文件：每次只解析上次之后新追加的完整 box（docs/03 §4.2）。
type Scanner struct {
	f       File
	trex    map[uint32]*mp4.TrexBox
	pos     int64 // 下一个 box 的位置
	pending *mp4.MoofBox
	moofAt  int64

	untilInit bool // 解析到 moov 就停
	hasLimit  bool // 只解析从不超过 limit 的位置开始的 box
	limit     int64
}

// File 返回目前解析到的结果。返回值与 Scanner 共享数据，之后的 Scan 会继续追加。
func (s *Scanner) File() *File {
	f := s.f
	f.Truncated = f.Truncated || s.pending != nil
	return &f
}

// ReadRange 解析初始化段，以及从 [from, to] 之间开始的片段（to < 0 表示到文件末尾）。
// 回放时用切分点记录的位置只读需要的部分（docs/03 §5.3）。init 是 ftyp + moov 的原始字节。
func ReadRange(path string, from, to int64) (f *File, init []byte, err error) {
	fh, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer fh.Close()
	st, err := fh.Stat()
	if err != nil {
		return nil, nil, err
	}
	s := Scanner{untilInit: true}
	if err := s.Scan(fh, st.Size()); err != nil {
		return nil, nil, err
	}
	if s.f.InitEnd == 0 {
		return nil, nil, errNoMoov
	}
	init = make([]byte, s.f.InitEnd)
	if _, err := fh.ReadAt(init, 0); err != nil {
		return nil, nil, err
	}
	if from < s.f.InitEnd {
		from = s.f.InitEnd
	}
	s.untilInit, s.pos, s.hasLimit, s.limit = false, from, to >= 0, to
	if err := s.Scan(fh, st.Size()); err != nil {
		return nil, nil, err
	}
	return s.File(), init, nil
}

// Drain 返回上次 Drain 之后新解析出的片段，并不再保留它们。跟踪正在写入的文件时用它控制内存。
func (s *Scanner) Drain() []Part {
	p := s.f.Parts
	s.f.Parts = nil
	return p
}

// Pos 返回已经解析完的字节数。
func (s *Scanner) Pos() int64 { return s.pos }

// ScanFile 打开文件并继续解析。
func (s *Scanner) ScanFile(path string) error {
	fh, err := os.Open(path)
	if err != nil {
		return err
	}
	defer fh.Close()
	st, err := fh.Stat()
	if err != nil {
		return err
	}
	return s.Scan(fh, st.Size())
}

// Scan 从上次停下的位置继续解析，size 是文件当前的大小。末尾不完整的 box 留到下次。
func (s *Scanner) Scan(r io.ReadSeeker, size int64) error {
	s.f.Truncated = false
	for s.pos < size {
		if (s.untilInit && s.f.InitEnd > 0) || (s.hasLimit && s.pos > s.limit && s.pending == nil) {
			return nil
		}
		hdr, err := readBoxHeader(r, s.pos, size)
		if err != nil {
			if errors.Is(err, errIncomplete) {
				s.f.Truncated = true
				return nil
			}
			return err
		}
		switch hdr.typ {
		case "moov", "moof":
			if _, err := r.Seek(s.pos, io.SeekStart); err != nil {
				return err
			}
			box, err := mp4.DecodeBox(uint64(s.pos), bufio.NewReader(io.LimitReader(r, hdr.size)))
			if err != nil {
				return fmt.Errorf("decode %s at %d: %w", hdr.typ, s.pos, err)
			}
			if moov, ok := box.(*mp4.MoovBox); ok {
				s.f.Tracks, s.trex = tracksOf(moov)
				s.f.InitEnd = s.pos + hdr.size
			} else {
				s.pending, s.moofAt = box.(*mp4.MoofBox), s.pos
			}
		case "mdat":
			if s.pending != nil {
				part, err := partOf(s.pending, s.moofAt, s.pos+hdr.size, s.trex)
				if err != nil {
					return err
				}
				s.f.Parts = append(s.f.Parts, part)
				s.pending = nil
			}
		}
		s.pos += hdr.size
	}
	return nil
}

var errIncomplete = errors.New("incomplete box")

type boxHeader struct {
	typ  string
	size int64
}

func readBoxHeader(r io.ReadSeeker, pos, fileSize int64) (boxHeader, error) {
	if fileSize-pos < 8 {
		return boxHeader{}, errIncomplete
	}
	if _, err := r.Seek(pos, io.SeekStart); err != nil {
		return boxHeader{}, err
	}
	var b [16]byte
	if _, err := io.ReadFull(r, b[:8]); err != nil {
		return boxHeader{}, err
	}
	size := int64(binary.BigEndian.Uint32(b[:4]))
	typ := string(b[4:8])
	switch size {
	case 1:
		if fileSize-pos < 16 {
			return boxHeader{}, errIncomplete
		}
		if _, err := io.ReadFull(r, b[8:16]); err != nil {
			return boxHeader{}, err
		}
		size = int64(binary.BigEndian.Uint64(b[8:16]))
	case 0: // 一直到文件末尾
		size = fileSize - pos
	}
	if size < 8 {
		return boxHeader{}, fmt.Errorf("invalid box size %d at %d", size, pos)
	}
	if pos+size > fileSize {
		return boxHeader{}, errIncomplete
	}
	return boxHeader{typ: typ, size: size}, nil
}

func tracksOf(moov *mp4.MoovBox) ([]Track, map[uint32]*mp4.TrexBox) {
	var tracks []Track
	for _, trak := range moov.Traks {
		t := Track{ID: trak.Tkhd.TrackID}
		if trak.Mdia != nil && trak.Mdia.Mdhd != nil {
			t.Timescale = trak.Mdia.Mdhd.Timescale
		}
		if trak.Mdia != nil && trak.Mdia.Hdlr != nil {
			switch trak.Mdia.Hdlr.HandlerType {
			case "vide":
				t.Kind = "video"
			case "soun":
				t.Kind = "audio"
			}
		}
		if stsd := trak.Mdia.Minf.Stbl.Stsd; stsd != nil && len(stsd.Children) > 0 {
			t.Codec = stsd.Children[0].Type()
		}
		tracks = append(tracks, t)
	}
	trex := map[uint32]*mp4.TrexBox{}
	if moov.Mvex != nil {
		for _, t := range moov.Mvex.Trexs {
			trex[t.TrackID] = t
		}
	}
	return tracks, trex
}

// isSync 只看 sample_is_non_sync_sample 位。MediaMTX 给关键帧写的标志是 0（不设置 depends_on），
// mp4ff 的 Sample.IsSync 还要求 depends_on == 2，会把这些关键帧判为非关键帧。
func isSync(flags uint32) bool { return flags&0x00010000 == 0 }

func partOf(moof *mp4.MoofBox, moofAt, end int64, trex map[uint32]*mp4.TrexBox) (Part, error) {
	p := Part{Offset: moofAt, End: end}
	for _, traf := range moof.Trafs {
		tfhd := traf.Tfhd
		base := moofAt // 默认以 moof 为基准（default-base-is-moof）
		if tfhd.HasBaseDataOffset() {
			base = int64(tfhd.BaseDataOffset)
		}
		var dts uint64
		if traf.Tfdt != nil {
			dts = traf.Tfdt.BaseMediaDecodeTime()
		}
		for _, trun := range traf.Truns {
			trun.AddSampleDefaultValues(tfhd, trex[tfhd.TrackID])
			off := base + int64(trun.DataOffset)
			for _, s := range trun.GetSamples() {
				p.Samples = append(p.Samples, Sample{
					Track: tfhd.TrackID, DTS: dts, Duration: s.Dur, CTSOffset: s.CompositionTimeOffset,
					Size: s.Size, Offset: off, Sync: isSync(s.Flags),
				})
				dts += uint64(s.Dur)
				off += int64(s.Size)
			}
		}
	}
	return p, nil
}
