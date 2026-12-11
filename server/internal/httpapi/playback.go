package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"easyeye/internal/apierr"
	"easyeye/internal/db/store"
	"easyeye/internal/playback"
)

var errNoRecording = apierr.New(http.StatusNotFound, "no_recording", "no recording at or around the requested time")

// GetPlayback 返回包含 at 的回放窗口（docs/03 §5.1）。
func (s *Server) GetPlayback(ctx context.Context, req GetPlaybackRequestObject) (GetPlaybackResponseObject, error) {
	if err := s.canPlayback(ctx, req.Id); err != nil {
		return nil, err
	}
	at := req.Params.At
	backward := req.Params.Direction != nil && *req.Params.Direction == GetPlaybackParamsDirectionBackward
	q := s.db.Queries()

	// 起点：包含 at 的文件；没有时按方向取下一个或上一个
	var start *store.RecordingSegment
	before, err := q.LastRecordingBefore(ctx, store.LastRecordingBeforeParams{CameraID: req.Id, AtMs: at.UnixMilli()})
	switch {
	case err == nil:
		if at.UnixMilli() < before.EndMs || backward {
			start = &before
		}
	case !errors.Is(err, sql.ErrNoRows):
		return nil, err
	}
	if start == nil && !backward {
		after, err := q.FirstRecordingAfter(ctx, store.FirstRecordingAfterParams{CameraID: req.Id, AtMs: at.UnixMilli()})
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if err == nil {
			start = &after
		}
	}
	if start == nil {
		return nil, errNoRecording
	}
	w, err := s.buildWindow(ctx, req.Id, *start)
	if err != nil {
		return nil, err
	}
	// at 在窗口结束处或之后（例如客户端播完后以 windowEnd 请求下一段）：取之后的下一段，不能返回同一个窗口
	if !backward && !at.Before(w.End()) && !w.Live() {
		last := w.Files[len(w.Files)-1]
		next, err := q.FirstRecordingAfter(ctx, store.FirstRecordingAfterParams{CameraID: req.Id, AtMs: last.Start.UnixMilli()})
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errNoRecording
		}
		if err != nil {
			return nil, err
		}
		if w, err = s.buildWindow(ctx, req.Id, next); err != nil {
			return nil, err
		}
	}
	key := fmt.Sprintf("%d-%d", w.Files[0].ID, w.Files[len(w.Files)-1].ID)
	return GetPlayback200JSONResponse(PlaybackWindow{
		WindowStart: w.Start.In(at.Location()), WindowEnd: w.End().In(at.Location()),
		Offset: w.SeekOffset(at), Live: w.Live(),
		Playlist: fmt.Sprintf("%s/media/cameras/%d/vod/%s/index.m3u8", basePath, req.Id, key),
	}), nil
}

// buildWindow 从起始文件开始，按录像索引组成回放窗口。
func (s *Server) buildWindow(ctx context.Context, cameraID int64, first store.RecordingSegment) (*playback.Window, error) {
	rows, err := s.db.Queries().ListRecordingsFrom(ctx, store.ListRecordingsFromParams{
		CameraID: cameraID, FromMs: first.StartMs, ToMs: first.StartMs + (playback.MaxWindow + time.Minute).Milliseconds(),
	})
	if err != nil {
		return nil, err
	}
	var recs []*playback.Recording
	for _, row := range rows {
		r, ok := playback.FromIndex(row, s.recordingsDir, s.liveRecordings)
		if !ok {
			if row.ID == first.ID {
				return nil, errNoRecording // 例如刚开始录、还没有一个完整的分片
			}
			break
		}
		recs = append(recs, r)
	}
	if len(recs) == 0 {
		return nil, errNoRecording
	}
	w, err := playback.BuildWindow(recs, recs[0].Start)
	if err != nil || w.Files[0].ID != first.ID {
		return nil, errNoRecording
	}
	return w, nil
}

// vodWindow 按地址中的 {第一个文件 ID}-{最后一个文件 ID} 重建窗口。
func (s *Server) vodWindow(ctx context.Context, cameraID int64, key string) (*playback.Window, error) {
	a, b, ok := strings.Cut(key, "-")
	firstID, err1 := strconv.ParseInt(a, 10, 64)
	lastID, err2 := strconv.ParseInt(b, 10, 64)
	if !ok || err1 != nil || err2 != nil {
		return nil, apierr.NotFound("no such playback window")
	}
	first, err := s.db.Queries().GetRecording(ctx, firstID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && first.CameraID != cameraID) {
		return nil, apierr.NotFound("no such playback window")
	}
	if err != nil {
		return nil, err
	}
	w, err := s.buildWindow(ctx, cameraID, first)
	if err != nil {
		return nil, err
	}
	if !w.Until(lastID) {
		return nil, apierr.NotFound("no such playback window")
	}
	return w, nil
}

// vodRoutes 注册回放的列表和分片（docs/03 §5.2、§5.3）。和其他媒体接口一样手写。
func (s *Server) vodRoutes(handle func(method, pattern, operationID string, h http.HandlerFunc), writeErr func(http.ResponseWriter, *http.Request, error)) {
	handle(http.MethodGet, "/media/cameras/{id}/vod/*", "GetVod", func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
		if err != nil {
			writeErr(w, r, apierr.BadRequest("invalid camera id"))
			return
		}
		if err := s.canPlayback(ctx, id); err != nil {
			writeErr(w, r, err)
			return
		}
		parts := strings.Split(chi.URLParam(r, "*"), "/")
		win, err := s.vodWindow(ctx, id, parts[0])
		if err != nil {
			writeErr(w, r, err)
			return
		}
		switch {
		case len(parts) == 2 && parts[1] == "index.m3u8":
			pl := win.Playlist(func(file, seg int) string {
				if seg < 0 {
					return "init.mp4"
				}
				return fmt.Sprintf("seg/%d/%d.m4s", win.Files[file].ID, seg)
			})
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = w.Write([]byte(pl))
		case len(parts) == 2 && parts[1] == "init.mp4":
			init, err := win.ReadInit()
			if err != nil {
				writeErr(w, r, s.recordingFileErr(err))
				return
			}
			w.Header().Set("Content-Type", "video/mp4")
			w.Header().Set("Cache-Control", "private, max-age=86400")
			_, _ = w.Write(init)
		case len(parts) == 4 && parts[1] == "seg" && strings.HasSuffix(parts[3], ".m4s"):
			fileID, err1 := strconv.ParseInt(parts[2], 10, 64)
			seg, err2 := strconv.Atoi(strings.TrimSuffix(parts[3], ".m4s"))
			file, ok := win.FileIndex(fileID)
			if err1 != nil || err2 != nil || !ok {
				writeErr(w, r, apierr.NotFound("no such segment"))
				return
			}
			// 先生成到内存：失败时还能返回错误码。一个分片通常 1～4 MB
			var buf bytes.Buffer
			if err := win.WriteSegment(&buf, file, seg); err != nil {
				writeErr(w, r, s.recordingFileErr(err))
				return
			}
			w.Header().Set("Content-Type", "video/iso.segment")
			// 列出的分片都已录完，内容不会再变
			w.Header().Set("Cache-Control", "private, max-age=86400")
			w.Header().Set("Content-Length", strconv.Itoa(buf.Len()))
			_, _ = w.Write(buf.Bytes())
		default:
			writeErr(w, r, apierr.NotFound("no such playback resource"))
		}
	})
}

// recordingFileErr 处理读取录像文件的错误：文件已被清理时是 404，其余是内部错误。
func (s *Server) recordingFileErr(err error) error {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, playback.ErrNoSegment) || errors.Is(err, playback.ErrRecording) {
		return apierr.NotFound("recording is no longer available")
	}
	return apierr.Internal(err)
}
