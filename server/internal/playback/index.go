package playback

import (
	"path/filepath"
	"time"

	"easyeye/internal/db/store"
	"easyeye/internal/recording"
)

// LiveSource 提供正在写入的文件目前的切分点（*recording.Indexer）。
type LiveSource interface {
	Live(rel string) (recording.Live, bool)
}

// FromIndex 把录像索引中的一行转为回放信息。root 是录像目录。
// 正在写入、但索引器没有在跟踪的文件（例如服务刚启动，钩子还没到）暂时不能回放，返回 false。
func FromIndex(row store.RecordingSegment, root string, live LiveSource) (*Recording, bool) {
	r := &Recording{
		ID: row.ID, Path: filepath.Join(root, filepath.FromSlash(row.Path)), Start: time.UnixMilli(row.StartMs),
		Duration: time.Duration(row.EndMs-row.StartMs) * time.Millisecond, InitHash: row.InitHash,
	}
	switch row.Status {
	case recording.StatusComplete:
		ts, cuts, err := recording.DecodeCuts(row.CutIndex)
		if err != nil || len(cuts) == 0 {
			return nil, false
		}
		r.Timescale, r.Cuts = ts, cuts
	case recording.StatusRecording:
		if live == nil {
			return nil, false
		}
		l, ok := live.Live(row.Path)
		// 至少要有两个切分点，才有一个已经录完的分片
		if !ok || len(l.Cuts) < 2 {
			return nil, false
		}
		r.Timescale, r.Cuts, r.InitHash, r.Live = l.Timescale, l.Cuts, l.InitHash, true
		// 能播放的部分到最后一个切分点为止，之后的还在录（Playlist 不列出最后一个分片）
		last := l.Cuts[len(l.Cuts)-1]
		r.Duration = ticks(last.DTS, l.Timescale)
	default:
		return nil, false
	}
	return r, true
}

// Until 去掉窗口中 ID 为 lastID 的文件之后的文件。回放地址中记录了窗口的最后一个文件，
// 之后再请求时，即使后面又录了新文件，窗口内容也不变。没有这个文件时返回 false。
func (w *Window) Until(lastID int64) bool {
	for i, f := range w.Files {
		if f.ID == lastID {
			w.Files, w.offset, w.end = w.Files[:i+1], w.offset[:i+1], w.end[:i+1]
			return true
		}
	}
	return false
}

// FileIndex 返回 ID 为 id 的文件在窗口中的序号。
func (w *Window) FileIndex(id int64) (int, bool) {
	for i, f := range w.Files {
		if f.ID == id {
			return i, true
		}
	}
	return 0, false
}

// SeekOffset 返回时刻 at 在窗口内的秒数，限制在 0 到最后一个分片的开始之间。
func (w *Window) SeekOffset(at time.Time) float64 {
	n := len(w.Files) - 1
	last := w.Files[n]
	lastSeg := len(last.Cuts) - 1
	if last.Live {
		lastSeg--
	}
	limit := w.offset[n] + last.cutTime(max(0, lastSeg))
	return min(max(0, at.Sub(w.Start)), limit).Seconds()
}

// Covers 判断 at 是否在文件的可播放范围内。
func (r *Recording) Covers(at time.Time) bool {
	return len(r.Cuts) > 0 && at.Before(r.Start.Add(r.playable()))
}
