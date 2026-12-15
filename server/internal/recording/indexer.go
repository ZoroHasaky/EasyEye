package recording

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"easyeye/internal/db"
	"easyeye/internal/db/store"
)

const (
	// MinCut 是回放分片的最短时长（docs/03 §4.2）。
	MinCut = 4 * time.Second

	scanInterval      = 2 * time.Second
	progressInterval  = 10 * time.Second // 正在写入的文件多久更新一次 end_ms
	reconcileInterval = 10 * time.Minute
	// staleAfter：没有被跟踪、超过这么久没有修改的文件，视为 MediaMTX 已不再写入
	staleAfter = time.Minute
	// trackedStaleAfter：跟踪中的文件超过这么久没有变长，视为 MediaMTX 已不再写入。MediaMTX 每秒写一个片段，
	// 摄像头断流时约 10 秒后结束这个文件
	trackedStaleAfter = 2 * time.Minute
)

const (
	StatusRecording = "recording"
	StatusComplete  = "complete"
	StatusDamaged   = "damaged"
)

// Indexer 维护录像文件索引（docs/03 §4.2、§4.3）：
//   - MediaMTX 的 segment-create 钩子到达后开始跟踪文件，每 2 秒解析新追加的片段，计算切分点；
//   - segment-complete 到达后写入切分点，状态改为 complete；
//   - 启动时和每 10 分钟与磁盘对账。
type Indexer struct {
	db   *db.DB
	root string // 录像目录
	log  *slog.Logger
	now  func() time.Time

	mu      sync.Mutex
	tracked map[string]*tracker // 键是相对路径
	// early 记下 segment-complete 先于 segment-create 到达的文件和到达的时刻。不到 1 秒的文件（例如刚开始录就因为
	// 改了设置而重来）两个钩子几乎同时启动，顺序不定；之后到达的 segment-create 不能再把它当作正在写入，
	// 否则它一直停在 recording，回放到它就以为后面没有录像了
	early map[string]time.Time
	// started 在第一次对账后置为 true。第一次对账在 MediaMTX 启动之前，不会有文件正在写入
	started bool
}

func NewIndexer(d *db.DB, root string, log *slog.Logger) *Indexer {
	return &Indexer{db: d, root: root, log: log, now: time.Now, tracked: map[string]*tracker{}, early: map[string]time.Time{}}
}

// tracker 跟踪一个正在写入的文件。已解析的片段只保留切分点和时长，不保留每一帧。
type tracker struct {
	id        int64
	rel       string
	start     time.Time
	sc        Scanner
	timescale uint32
	videoID   uint32
	firstDTS  uint64
	endDTS    uint64
	hasVideo  bool
	cuts      []Cut
	initHash  []byte
	size      int64
	lastSaved time.Time
	grewAt    time.Time // 最近一次发现文件变长的时刻
}

// rel 把 MediaMTX 给出的绝对路径换成相对录像目录的路径。不在录像目录下的返回错误。
func (x *Indexer) rel(p string) (string, error) {
	r, err := filepath.Rel(x.root, p)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) || filepath.IsAbs(r) {
		return "", errors.New("segment outside the recordings directory: " + p)
	}
	return filepath.ToSlash(r), nil
}

// SegmentCreated 处理 segment-create 钩子：登记新文件并开始跟踪。
func (x *Indexer) SegmentCreated(ctx context.Context, absPath string) {
	rel, err := x.rel(absPath)
	if err != nil {
		x.log.Warn("recording index", "err", err)
		return
	}
	camID, start, err := ParseName(rel)
	if err != nil {
		return // 不是主码流录像
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if _, ok := x.tracked[rel]; ok {
		return
	}
	if at, ok := x.early[rel]; ok {
		delete(x.early, rel)
		if x.now().Sub(at) < staleAfter {
			return // segment-complete 已经先到了，文件已经写完
		}
	}
	now := x.now().UnixMilli()
	id, err := x.db.Queries().CreateRecording(ctx, store.CreateRecordingParams{
		CameraID: camID, Path: rel, StartMs: start.UnixMilli(), EndMs: start.UnixMilli(),
		Status: StatusRecording, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		// 已经登记过：例如对账先登记了这个文件，或者 MediaMTX 写入出错后重新创建了同名文件（磁盘写满时 fn 上遇到）
		row, gerr := x.db.Queries().GetRecordingByPath(ctx, rel)
		if gerr != nil || row.Status == "deleting" {
			x.log.Warn("recording index: create", "file", rel, "err", err)
			return
		}
		if row.Status != StatusRecording {
			if err := x.db.Queries().ReopenRecording(ctx, store.ReopenRecordingParams{UpdatedAt: now, ID: row.ID}); err != nil {
				x.log.Warn("recording index: reopen", "file", rel, "err", err)
				return
			}
		}
		id = row.ID
	}
	x.tracked[rel] = &tracker{id: id, rel: rel, start: start, grewAt: x.now()}
	x.log.Debug("recording started", "camera", camID, "file", rel)
}

// SegmentCompleted 处理 segment-complete 钩子：解析到文件末尾，写入切分点。
func (x *Indexer) SegmentCompleted(ctx context.Context, absPath string) {
	rel, err := x.rel(absPath)
	if err != nil {
		x.log.Warn("recording index", "err", err)
		return
	}
	if _, _, err := ParseName(rel); err != nil {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	t, ok := x.tracked[rel]
	if !ok {
		// 没收到 segment-create（例如服务刚启动），或者它还没到（见 early），按对账的方式补录
		x.indexWholeLocked(ctx, rel)
		now := x.now()
		for p, at := range x.early {
			if now.Sub(at) >= staleAfter {
				delete(x.early, p)
			}
		}
		x.early[rel] = now
		return
	}
	delete(x.tracked, rel)
	x.finishLocked(ctx, t)
}

// Run 定时解析正在写入的文件，并定时对账，直到 ctx 结束。
func (x *Indexer) Run(ctx context.Context) {
	scan := time.NewTicker(scanInterval)
	defer scan.Stop()
	rec := time.NewTicker(reconcileInterval)
	defer rec.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-scan.C:
			x.scanTracked(ctx)
		case <-rec.C:
			if err := x.Reconcile(ctx); err != nil && ctx.Err() == nil {
				x.log.Warn("recording reconcile", "err", err)
			}
		}
	}
}

func (x *Indexer) scanTracked(ctx context.Context) {
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, t := range x.tracked {
		if err := x.advance(t); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				delete(x.tracked, t.rel)
				continue
			}
			x.log.Warn("recording index: parse", "file", t.rel, "err", err)
			continue
		}
		if x.now().Sub(t.lastSaved) >= progressInterval {
			x.saveProgress(ctx, t)
		}
	}
}

// advance 解析新追加的片段，更新切分点和时长。
func (x *Indexer) advance(t *tracker) error {
	full := filepath.Join(x.root, filepath.FromSlash(t.rel))
	if err := t.sc.ScanFile(full); err != nil {
		return err
	}
	f := t.sc.File()
	if t.timescale == 0 && f.InitEnd > 0 {
		if v, ok := f.Video(); ok {
			t.timescale, t.videoID = v.Timescale, v.ID
		}
		if init, err := readInit(full, f.InitEnd); err == nil {
			t.initHash = InitHash(init)
		}
	}
	minTicks := uint64(MinCut.Seconds() * float64(t.timescale))
	for _, p := range t.sc.Drain() {
		for _, s := range p.Samples {
			if t.timescale == 0 || s.Track != t.videoID {
				continue
			}
			if !t.hasVideo {
				t.firstDTS, t.hasVideo = s.DTS, true
			}
			t.endDTS = s.DTS + uint64(s.Duration)
			if s.Sync && (len(t.cuts) == 0 || s.DTS-t.cuts[len(t.cuts)-1].DTS >= minTicks) {
				t.cuts = append(t.cuts, Cut{DTS: s.DTS, Offset: p.Offset})
			}
		}
	}
	if pos := t.sc.Pos(); pos > t.size {
		t.grewAt = x.now()
	}
	t.size = t.sc.Pos()
	return nil
}

// Live 是正在写入的文件目前的切分点，回放最近的录像时使用（docs/03 §4.2 第 4 条）。
type Live struct {
	Timescale uint32
	Cuts      []Cut
	InitHash  []byte
}

// Live 返回正在写入的文件（相对路径）目前的切分点。文件没有在跟踪时返回 false。
func (x *Indexer) Live(rel string) (Live, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	t, ok := x.tracked[rel]
	if !ok || t.timescale == 0 {
		return Live{}, false
	}
	return Live{Timescale: t.timescale, Cuts: append([]Cut(nil), t.cuts...), InitHash: t.initHash}, true
}

func (t *tracker) endMs() int64 {
	if !t.hasVideo || t.timescale == 0 {
		return t.start.UnixMilli()
	}
	d := time.Duration((t.endDTS - t.firstDTS) * uint64(time.Second) / uint64(t.timescale))
	return t.start.Add(d).UnixMilli()
}

func (x *Indexer) saveProgress(ctx context.Context, t *tracker) {
	err := x.db.Queries().UpdateRecordingProgress(ctx, store.UpdateRecordingProgressParams{
		EndMs: t.endMs(), SizeBytes: t.size, InitHash: t.initHash, UpdatedAt: x.now().UnixMilli(), ID: t.id,
	})
	if err != nil {
		x.log.Warn("recording index: save progress", "file", t.rel, "err", err)
		return
	}
	t.lastSaved = x.now()
}

// finishLocked 解析到文件末尾（忽略末尾不完整的 box），写入切分点。没有视频关键帧的文件标记为 damaged。
func (x *Indexer) finishLocked(ctx context.Context, t *tracker) {
	err := x.advance(t)
	status := StatusComplete
	if err != nil || t.timescale == 0 || len(t.cuts) == 0 {
		status = StatusDamaged
		if errors.Is(err, fs.ErrNotExist) {
			if err := x.db.Queries().DeleteRecording(ctx, t.id); err != nil {
				x.log.Warn("recording index: delete", "file", t.rel, "err", err)
			}
			return
		}
		x.log.Warn("recording damaged", "file", t.rel, "err", err, "cuts", len(t.cuts))
	}
	var cuts []byte
	if status == StatusComplete {
		cuts = EncodeCuts(t.timescale, t.cuts)
	}
	err = x.db.Queries().FinishRecording(ctx, store.FinishRecordingParams{
		EndMs: t.endMs(), SizeBytes: t.size, Status: status, InitHash: t.initHash, CutIndex: cuts,
		UpdatedAt: x.now().UnixMilli(), ID: t.id,
	})
	if err != nil {
		x.log.Warn("recording index: finish", "file", t.rel, "err", err)
		return
	}
	x.log.Debug("recording indexed", "file", t.rel, "status", status, "cuts", len(t.cuts), "bytes", t.size)
}

// indexWholeLocked 解析一个没有被跟踪的文件，登记或更新为 complete / damaged。
func (x *Indexer) indexWholeLocked(ctx context.Context, rel string) {
	_, start, err := ParseName(rel)
	if err != nil {
		return
	}
	t := &tracker{rel: rel, start: start}
	row, err := x.db.Queries().GetRecordingByPath(ctx, rel)
	switch {
	case err == nil:
		t.id = row.ID
	case errors.Is(err, sql.ErrNoRows):
		camID, _, _ := ParseName(rel)
		now := x.now().UnixMilli()
		t.id, err = x.db.Queries().CreateRecording(ctx, store.CreateRecordingParams{
			CameraID: camID, Path: rel, StartMs: start.UnixMilli(), EndMs: start.UnixMilli(),
			Status: StatusRecording, CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			// 通常是摄像头记录已不存在（例如换了数据库），文件留在磁盘上
			x.log.Warn("recording index: register", "file", rel, "err", err)
			return
		}
	default:
		x.log.Warn("recording index: lookup", "file", rel, "err", err)
		return
	}
	x.finishLocked(ctx, t)
}

// Reconcile 扫描录像目录并与索引比对（docs/03 §4.3）。第一次调用应在 MediaMTX 启动之前。
func (x *Indexer) Reconcile(ctx context.Context) error {
	x.finishStale(ctx)
	rows, err := x.db.Queries().ListRecordingFiles(ctx)
	if err != nil {
		return err
	}
	indexed := make(map[string]store.ListRecordingFilesRow, len(rows))
	for _, r := range rows {
		indexed[r.Path] = r
	}
	var added, finished, removed int
	err = filepath.WalkDir(x.root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == x.root {
				return err
			}
			return nil // 单个目录读不了，跳过
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.IsDir() || !strings.HasSuffix(p, ".mp4") {
			return nil
		}
		rel, err := x.rel(p)
		if err != nil {
			return nil
		}
		if _, _, err := ParseName(rel); err != nil {
			return nil
		}
		row, known := indexed[rel]
		delete(indexed, rel)
		if known && row.Status != StatusRecording {
			return nil
		}
		x.mu.Lock()
		defer x.mu.Unlock()
		if _, ok := x.tracked[rel]; ok {
			return nil
		}
		// 刚修改过的文件可能还在写入，钩子稍后会到，下一轮再看
		if info, err := d.Info(); err != nil || (x.started && x.now().Sub(info.ModTime()) < staleAfter) {
			return nil
		}
		x.indexWholeLocked(ctx, rel)
		if known {
			finished++
		} else {
			added++
		}
		return nil
	})
	if err != nil {
		return err
	}
	// 剩下的是有索引、磁盘上已没有文件的记录
	for rel, r := range indexed {
		x.mu.Lock()
		_, live := x.tracked[rel]
		x.mu.Unlock()
		if live {
			continue
		}
		if _, err := os.Stat(filepath.Join(x.root, filepath.FromSlash(rel))); !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err := x.db.Queries().DeleteRecording(ctx, r.ID); err != nil {
			return err
		}
		removed++
		x.log.Warn("recording file missing; index entry removed", "file", rel)
	}
	x.mu.Lock()
	x.started = true
	x.mu.Unlock()
	if added+finished+removed > 0 {
		x.log.Info("recordings reconciled", "added", added, "finished", finished, "removed", removed)
	}
	return nil
}

// finishStale 给跟踪中、超过 trackedStaleAfter 没有变长的文件收尾：MediaMTX 已不再写入，segment-complete 丢了
// 或者先到了（见 Indexer.early）。不收尾的话文件一直停在 recording，回放到它就以为后面没有录像了。
func (x *Indexer) finishStale(ctx context.Context) {
	x.mu.Lock()
	defer x.mu.Unlock()
	for rel, t := range x.tracked {
		if x.now().Sub(t.grewAt) < trackedStaleAfter {
			continue
		}
		delete(x.tracked, rel)
		x.finishLocked(ctx, t)
		x.log.Warn("recording stopped growing without segment-complete; finished", "file", rel)
	}
}

func readInit(path string, n int64) ([]byte, error) {
	fh, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	b := make([]byte, n)
	if _, err := fh.ReadAt(b, 0); err != nil {
		return nil, err
	}
	return b, nil
}
