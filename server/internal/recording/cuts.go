package recording

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Cut 是一个回放切分点：视频关键帧的解码时间，以及它所在片段（moof）在文件中的位置。
type Cut struct {
	DTS    uint64 // 视频 timescale
	Offset int64  // 所在 moof 的位置，回放时从这里开始解析
}

// CutPoints 从文件开头起，每隔 min 以上取下一个视频关键帧作为切分点（docs/03 §4.2）。
// 片段（part）不一定从关键帧开始，所以按帧标志计算。
func CutPoints(f *File, min time.Duration) []Cut {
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
				cuts = append(cuts, Cut{DTS: s.DTS, Offset: p.Offset})
			}
		}
	}
	return cuts
}

const cutIndexVersion = 1

// EncodeCuts 把切分点编码为 recording_segments.cut_index：版本、视频 timescale、个数，
// 之后每个切分点是与前一个的时间差和位置差（varint）。15 分钟的文件约 1～2 KB。
func EncodeCuts(timescale uint32, cuts []Cut) []byte {
	b := []byte{cutIndexVersion}
	b = binary.AppendUvarint(b, uint64(timescale))
	b = binary.AppendUvarint(b, uint64(len(cuts)))
	var dts uint64
	var off int64
	for _, c := range cuts {
		b = binary.AppendUvarint(b, c.DTS-dts)
		b = binary.AppendVarint(b, c.Offset-off)
		dts, off = c.DTS, c.Offset
	}
	return b
}

// DecodeCuts 解码 EncodeCuts 的结果。
func DecodeCuts(b []byte) (timescale uint32, cuts []Cut, err error) {
	bad := errors.New("invalid cut index")
	if len(b) == 0 || b[0] != cutIndexVersion {
		return 0, nil, bad
	}
	b = b[1:]
	next := func() uint64 {
		v, n := binary.Uvarint(b)
		if n <= 0 {
			err = bad
			return 0
		}
		b = b[n:]
		return v
	}
	ts, count := next(), next()
	if err != nil || ts == 0 || ts > 1<<32-1 || count > uint64(len(b)) {
		return 0, nil, bad
	}
	cuts = make([]Cut, 0, count)
	var dts uint64
	var off int64
	for range count {
		dts += next()
		d, n := binary.Varint(b)
		if err != nil || n <= 0 {
			return 0, nil, bad
		}
		b = b[n:]
		off += d
		cuts = append(cuts, Cut{DTS: dts, Offset: off})
	}
	return uint32(ts), cuts, nil
}

// InitHash 返回初始化段中轨道描述（所有 stsd box）的 SHA-256。mvhd、tkhd 中含创建时间，不参与比较；
// 哈希相同的文件编码参数相同，回放时可以共用一个初始化段（docs/03 §5.1）。
func InitHash(init []byte) []byte {
	var key []byte
	for i := 0; i+8 <= len(init); i++ {
		if string(init[i+4:i+8]) != "stsd" {
			continue
		}
		size := int(binary.BigEndian.Uint32(init[i:]))
		if size >= 8 && i+size <= len(init) {
			key = append(key, init[i:i+size]...)
			i += size - 1
		}
	}
	if key == nil {
		key = init
	}
	s := sha256.Sum256(key)
	return s[:]
}

// fileName 匹配 MediaMTX 按 %path/%Y-%m-%d/%H-%M-%S-%f_%z 生成的主码流录像（%z 为 Z 或 ±hhmm）（mtx.NewConfig 中的 recordPath）。
var fileName = regexp.MustCompile(`^cam_(\d+)_main/(\d{4}-\d{2}-\d{2})/(\d{2})-(\d{2})-(\d{2})-(\d{6})_(Z|[+-]\d{4})\.mp4$`)

// ParseName 从相对录像目录的路径中取出摄像头 ID 和录像开始时间（第一帧的接收时间）。
func ParseName(rel string) (cameraID int64, start time.Time, err error) {
	rel = path.Clean(strings.ReplaceAll(rel, `\`, "/"))
	m := fileName.FindStringSubmatch(rel)
	if m == nil {
		return 0, time.Time{}, fmt.Errorf("not a recording file name: %q", rel)
	}
	cameraID, err = strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return 0, time.Time{}, err
	}
	// MediaMTX 在 UTC 时区写 Z，其他时区写 +0800 这样的偏移
	zone, err := time.Parse("Z0700", m[7])
	if err != nil {
		return 0, time.Time{}, err
	}
	day, err := time.ParseInLocation("2006-01-02", m[2], zone.Location())
	if err != nil {
		return 0, time.Time{}, err
	}
	n := func(s string) int { v, _ := strconv.Atoi(s); return v }
	start = time.Date(day.Year(), day.Month(), day.Day(), n(m[3]), n(m[4]), n(m[5]), n(m[6])*1000, zone.Location())
	return cameraID, start, nil
}
