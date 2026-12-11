package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"easyeye/internal/playback"
)

// 回放原型（M0-7）：按时刻查找连续录像，生成 HLS 点播列表，分片按需重新封装。
// 正式版的窗口和切分点来自数据库中的录像索引（docs/03 §4）；这里每次扫描目录，并缓存解析结果。

type recCache struct {
	mu    sync.Mutex
	items map[string]cachedRec
}

type cachedRec struct {
	size int64
	rec  *playback.Recording
}

var recs = recCache{items: map[string]cachedRec{}}

// loadRecordings 返回某个路径下所有已写完或正在写入的录像文件。已经被删除的文件从缓存中移除。
func (l *lab) loadRecordings(mtxPath string) ([]*playback.Recording, error) {
	root := filepath.Join(l.cfg.DataDir, "recordings", mtxPath)
	seen := map[string]bool{}
	defer func() {
		recs.mu.Lock()
		for p := range recs.items {
			if strings.HasPrefix(p, root) && !seen[p] {
				delete(recs.items, p)
			}
		}
		recs.mu.Unlock()
	}()
	var out []*playback.Recording
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".mp4") {
			return err
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		seen[p] = true
		recs.mu.Lock()
		c, ok := recs.items[p]
		recs.mu.Unlock()
		if ok && c.size == st.Size() {
			out = append(out, c.rec)
			return nil
		}
		start, err := parseSegmentName(filepath.Base(filepath.Dir(p)), filepath.Base(p))
		if err != nil {
			return nil
		}
		r, err := playback.Open(p, start)
		if err != nil {
			return nil // 刚创建、还没有关键帧的文件
		}
		recs.mu.Lock()
		recs.items[p] = cachedRec{size: st.Size(), rec: r}
		recs.mu.Unlock()
		out = append(out, r)
		return nil
	})
	return out, err
}

type windowCache struct {
	mu sync.Mutex
	m  map[string]*playback.Window
}

var windows = windowCache{m: map[string]*playback.Window{}}

func (l *lab) registerPlayback(mux *http.ServeMux) {
	camPath := func(r *http.Request) (string, bool) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil || !l.hasCamera(id) {
			return "", false
		}
		return mainPath(id), true
	}

	// GET /lab/recordings/{id}：录像文件列表（测试页用来选时刻）
	mux.HandleFunc("GET /lab/recordings/{id}", func(w http.ResponseWriter, r *http.Request) {
		p, ok := camPath(r)
		if !ok {
			http.NotFound(w, r)
			return
		}
		list, err := l.loadRecordings(p)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		type item struct {
			Start    time.Time `json:"start"`
			Duration float64   `json:"duration"`
			Cuts     int       `json:"cuts"`
		}
		var out []item
		for _, rec := range list {
			out = append(out, item{rec.Start, rec.Duration.Seconds(), len(rec.Cuts)})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	})

	// GET /api/v1/cameras/{id}/playback?at=RFC3339：返回包含该时刻的回放窗口（docs/03 §5.1）
	mux.HandleFunc("GET /api/v1/cameras/{id}/playback", func(w http.ResponseWriter, r *http.Request) {
		p, ok := camPath(r)
		if !ok {
			http.NotFound(w, r)
			return
		}
		at, err := time.Parse(time.RFC3339Nano, r.URL.Query().Get("at"))
		if err != nil {
			http.Error(w, "at: "+err.Error(), http.StatusBadRequest)
			return
		}
		list, err := l.loadRecordings(p)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		win, err := playback.BuildWindow(list, at)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		key := token()[:12]
		windows.mu.Lock()
		windows.m[key] = win
		windows.mu.Unlock()
		offset := max(0, at.Sub(win.Start).Seconds())
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"windowStart": win.Start, "windowEnd": win.End(), "offset": offset, "files": len(win.Files),
			"playlist": fmt.Sprintf("/api/v1/media/vod/%s/index.m3u8", key),
		})
	})

	window := func(r *http.Request) (*playback.Window, bool) {
		windows.mu.Lock()
		defer windows.mu.Unlock()
		win, ok := windows.m[r.PathValue("win")]
		return win, ok
	}
	mux.HandleFunc("GET /api/v1/media/vod/{win}/index.m3u8", func(w http.ResponseWriter, r *http.Request) {
		win, ok := window(r)
		if !ok {
			http.NotFound(w, r)
			return
		}
		pl := win.Playlist(func(file, seg int) string {
			if seg < 0 {
				return "init.mp4"
			}
			return fmt.Sprintf("seg/%d/%d.m4s", file, seg)
		})
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write([]byte(pl))
	})
	mux.HandleFunc("GET /api/v1/media/vod/{win}/init.mp4", func(w http.ResponseWriter, r *http.Request) {
		win, ok := window(r)
		if !ok {
			http.NotFound(w, r)
			return
		}
		init, err := win.ReadInit()
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write(init)
	})
	mux.HandleFunc("GET /api/v1/media/vod/{win}/seg/{file}/{seg}", func(w http.ResponseWriter, r *http.Request) {
		win, ok := window(r)
		if !ok {
			http.NotFound(w, r)
			return
		}
		file, err1 := strconv.Atoi(r.PathValue("file"))
		seg, err2 := strconv.Atoi(strings.TrimSuffix(r.PathValue("seg"), ".m4s"))
		if err1 != nil || err2 != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "video/iso.segment")
		w.Header().Set("Cache-Control", "private, max-age=86400")
		if err := win.WriteSegment(w, file, seg); err != nil {
			l.log.Warn("vod segment", "file", file, "seg", seg, "err", err)
			http.Error(w, err.Error(), http.StatusNotFound)
		}
	})
}
